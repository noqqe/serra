package serra

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var migrateStatus bool

// toDateTime best-effort converts a decoded legacy timestamp (typically a
// bson.DateTime) back into a bson.DateTime, falling back to now if
// it is missing or of an unexpected type.
func toDateTime(v interface{}) bson.DateTime {
	if dt, ok := v.(bson.DateTime); ok {
		return dt
	}
	return bson.NewDateTimeFromTime(time.Now())
}

func init() {
	migrateCmd.Flags().BoolVar(&migrateStatus, "status", false, "Show the database's current schema version without migrating")
	rootCmd.AddCommand(migrateCmd)
}

var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Bring the database up to the schema this version of serra expects",
	Long: `Brings the database up to date in two steps:

1. A one-time migration of the legacy "cards" collection, where older
   versions of serra stored ownership data (count, value history,
   added/updated timestamps) directly alongside the cached Scryfall data.
   This splits any such legacy documents into a pure Scryfall "cards"
   collection and a new "inventory" collection (one entry per
   card/finish/language/condition combination).

2. Applying any schema migrations needed to reach the current schema
   version (see 'serra migrate --status' for the database's current
   version).

It is safe to run multiple times.`,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Both paths below report on the legacy format themselves, so the
		// connect-time hint to run this command would only be noise.
		skipLegacyCheck = true

		if migrateStatus {
			return showSchemaStatus()
		}
		return runMigration()
	},
}

func showSchemaStatus() error {
	client := storageConnect()
	defer storageDisconnect(client)

	version, recorded, err := client.getSchemaVersion()
	if err != nil {
		fatal("Could not determine database schema version: %s", err.Error())
		return err
	}

	if recorded {
		fmt.Printf("Database schema version: %d\n", version)
	} else {
		fmt.Printf("Database schema version: %d (assumed, never recorded)\n", version)
	}
	fmt.Printf("Expected schema version: %d\n", CurrentSchemaVersion)

	// A pre-5.0 database records no version at all, so the numbers above
	// look fine while the ownership data still sits in the old format.
	legacy := client.hasLegacyOwnershipData()
	if legacy {
		fmt.Println("Ownership data: still in the pre-5.0 format")
	}

	if version < CurrentSchemaVersion || legacy {
		fmt.Println("Run 'serra migrate' to update.")
	}
	return nil
}

// legacyCard mirrors the pre-migration shape of a "cards" document, where
// ownership data lived alongside the Scryfall data.
type legacyCard struct {
	Card `bson:",inline"`

	Count       int64        `bson:"serra_count"`
	CountFoil   int64        `bson:"serra_count_foil"`
	CountEtched int64        `bson:"serra_count_etched"`
	PriceList   []PriceEntry `bson:"serra_prices"`
	Created     interface{}  `bson:"serra_created"`
	Updated     interface{}  `bson:"serra_updated"`
}

func runMigration() error {
	client := storageConnect()
	defer storageDisconnect(client)

	cardsColl := client.getCardsCollection()
	invColl := client.getInventoryCollection()

	cursor, err := cardsColl.Find(context.TODO(), bson.D{})
	if err != nil {
		fatal("Could not query cards collection: %s", err.Error())
		return err
	}

	var legacyCards []legacyCard
	if err := cursor.All(context.TODO(), &legacyCards); err != nil {
		fatal("Could not decode cards collection: %s", err.Error())
		return err
	}

	migratedCards := 0
	migratedEntries := 0

	for _, lc := range legacyCards {
		// Nothing to migrate for this doc: either already pure Scryfall
		// data, or an orphaned cache entry with no ownership at all.
		if lc.Count == 0 && lc.CountFoil == 0 && lc.CountEtched == 0 {
			continue
		}

		created := toDateTime(lc.Created)
		updated := toDateTime(lc.Updated)

		// Re-save the card as pure Scryfall data. This merges rather than
		// replaces, so the legacy serra_* fields are cleared separately once
		// their ownership data has been converted below.
		card := lc.Card
		if err := cardsColl.UpsertCard(&card); err != nil {
			printError("Could not migrate card %s: %s", card.ID, err.Error())
			continue
		}
		migratedCards++

		finishes := []struct {
			Finish string
			Count  int64
		}{
			{FinishNonfoil, lc.Count},
			{FinishFoil, lc.CountFoil},
			{FinishEtched, lc.CountEtched},
		}

		converted := true
		for _, f := range finishes {
			if f.Count <= 0 {
				continue
			}

			history := make([]PriceEntry, len(lc.PriceList))
			for i, p := range lc.PriceList {
				history[i] = priceEntryForFinish(p, f.Finish)
			}
			if len(history) == 0 {
				history = []PriceEntry{priceEntryForFinish(card.Prices, f.Finish)}
			}

			entry := InventoryEntry{
				ID:              inventoryID(card.ID, f.Finish, DefaultLanguage, DefaultCondition),
				CardID:          card.ID,
				Set:             card.Set,
				CollectorNumber: card.CollectorNumber,
				Finish:          f.Finish,
				Language:        DefaultLanguage,
				Condition:       DefaultCondition,
				Count:           f.Count,
				ValueHistory:    history,
				Created:         created,
				Updated:         updated,
			}

			if err := invColl.upsertMigratedEntry(&entry); err != nil {
				printError("Could not migrate inventory entry %s: %s", entry.ID, err.Error())
				converted = false
				continue
			}
			migratedEntries++
		}

		// Only once every finish made it across is it safe to drop the
		// legacy fields; otherwise leave them in place so re-running the
		// migration picks this card up again.
		if !converted {
			continue
		}
		if err := cardsColl.clearLegacyFields(card.ID); err != nil {
			printError("Could not clear legacy fields on card %s: %s", card.ID, err.Error())
		}
	}

	// Cards that were cached but never owned still carry the legacy fields
	// (with zero counts). The loop above skips them since there is nothing
	// to convert, so strip the fields in one go - otherwise the "run serra
	// migrate" hint would keep coming back after every migration.
	cleared, err := cardsColl.clearUnownedLegacyFields()
	if err != nil {
		printError("Could not clear legacy fields on unowned cards: %s", err.Error())
	}

	printSuccess("Migration finished: %d cards, %d inventory entries, %d unowned cards cleaned up", migratedCards, migratedEntries, cleared)

	if err := client.ApplySchemaMigrations(); err != nil {
		fatal("Could not apply schema migrations: %s", err.Error())
		return err
	}

	return nil
}
