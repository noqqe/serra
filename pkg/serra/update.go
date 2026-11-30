package serra

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
	"go.mongodb.org/mongo-driver/v2/bson"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

func init() {
	rootCmd.AddCommand(updateCmd)
}

var updateCmd = &cobra.Command{
	Aliases:       []string{"u"},
	Use:           "update",
	Short:         "update card values from scryfall",
	Long:          `the update mechanism iterates over each card in your collection and fetches its price. after all cards you own in a set are updated, the set value will update. after all sets are updated, the whole collection value is updated.`,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, setCodes []string) error {

		if len(setCodes) > 0 {
			printInfo("Starting update for sets: %s", Yellow("%s", strings.Join(setCodes, ", ")))
		} else {
			printInfo("Starting update for whole collection")
		}

		// One connection for the whole run, instead of several per set.
		client := storageConnect()
		defer storageDisconnect(client)

		if err := client.ensureIndexes(); err != nil {
			return err
		}

		updatedSets, err := fetchSets()
		if err != nil {
			printError("Could not fetch updated sets: %s", err)
			return err
		}

		updatedCards, err := fetchUpdatedCards()
		if err != nil {
			printError("Could not fetch updated cards: %s", err)
			return err
		}

		if err := importBulkCards(client, updatedCards); err != nil {
			printError("Could not import bulk cards: %s", err)
			return err
		}

		bulkIndex := newBulkCardIndex(updatedCards)

		if len(setCodes) > 0 {
			for _, setCode := range setCodes {
				updatedSet := updatedSets.GetSetByCode(setCode)
				if updatedSet == nil {
					printWarn("Skipped %s · not a set code Scryfall knows", setCode)
					continue
				}
				updateCardsOfSet(client, setCode, updatedSet, bulkIndex)
				updateSet(client, setCode, updatedSet)
			}
		} else {
			for _, set := range updatedSets.Data {
				updateCardsOfSet(client, set.Code, updatedSets.GetSetByCode(set.Code), bulkIndex)
				updateSet(client, set.Code, updatedSets.GetSetByCode(set.Code))
			}
			updateTotal(client)

		}
		printSuccess("Update finished")
		return nil
	},
}

func fetchUpdatedCards() ([]Card, error) {
	updatedCards := []Card{}

	// Fetch bulk file
	printInfo("Fetching bulk data from Scryfall…")
	downloadURL, err := fetchBulkDownloadURL()
	if err != nil {
		printError("Could not extract bulk download URL: %s", err)
		return updatedCards, err
	}
	printInfo("Found latest bulk file: %s", downloadURL)

	printInfo("Downloading bulk data file…")
	bulkFilePath, err := downloadBulkData(downloadURL)
	if err != nil {
		printError("Could not fetch bulk json from scryfall: %s", err)
		return updatedCards, err
	}

	printInfo("Loading bulk data file…")
	updatedCards, err = loadBulkFile(bulkFilePath)
	if err != nil {
		printError("Could not load bulk file: %s", err)
		return updatedCards, err
	}
	printInfo("Loaded %d cards, starting update", len(updatedCards))

	return updatedCards, nil
}

// importBulkCards caches every card from the Scryfall bulk file into the
// cards collection, appending a price snapshot to each - regardless of
// whether the card is owned. This is what allows price history to be
// tracked for cards outside of your collection.
func importBulkCards(client StorageClient, updatedCards []Card) error {

	printInfo("Importing %d cards from bulk data…", len(updatedCards))
	if err := client.getCardsCollection().UpsertCards(updatedCards); err != nil {
		return err
	}
	printSuccess("Imported bulk cards")
	return nil
}

// updateCardsOfSet refreshes the cached Scryfall data for every card owned
// in a set, and appends a new value snapshot to every inventory entry of
// that set.
func updateCardsOfSet(client StorageClient, setCode string, updatedSet *Set, bulkIndex bulkCardIndex) error {

	if updatedSet == nil {
		return fmt.Errorf("set %s is not known to Scryfall", setCode)
	}

	invColl := client.getInventoryCollection()

	// fetch all inventory entries owned in this set
	entries, _ := invColl.FindInventoryEntries(bson.D{{"set", setCode}}, bson.D{}, 0, 0)

	// if no cards in collection for this set, skip it
	if len(entries) == 0 {
		return errors.New("no cards in collection for this set, skipping update")
	}

	bar := progressbar.NewOptions(len(entries),
		progressbar.OptionSetWidth(50),
		progressbar.OptionSetDescription(fmt.Sprintf("%s, %s\t", updatedSet.ReleasedAt[0:4], Yellow(updatedSet.Code))),
		progressbar.OptionEnableColorCodes(true),
		progressbar.OptionShowCount(),
		progressbar.OptionSetTheme(progressbar.Theme{
			Saucer:        "[green]=[reset]",
			SaucerHead:    "[green]>[reset]",
			SaucerPadding: " ",
			BarStart:      "|",
			BarEnd:        "| " + updatedSet.Name,
		}),
	)

	now := bson.NewDateTimeFromTime(time.Now())

	// All writes for this set go out as one ordered BulkWrite below, rather
	// than one round trip per entry.
	var writes []mongo.WriteModel

	for _, entry := range entries {
		bar.Add(1)

		// fetch fresh scryfall data from bulk file (already cached into the
		// cards collection by importBulkCards for the whole bulk file)
		updatedCard, err := bulkIndex.get(setCode, entry.CollectorNumber)
		if err != nil {
			printError("%s", err)
			continue
		}

		// Scryfall occasionally re-keys a printing's ID. If that happened,
		// migrate this inventory entry to the new card ID so it keeps
		// pointing at valid Scryfall data.
		if updatedCard.ID != entry.CardID {
			writes = append(writes, mongo.NewDeleteOneModel().SetFilter(bson.M{"_id": entry.ID}))
			entry.CardID = updatedCard.ID
			entry.ID = inventoryID(updatedCard.ID, entry.Finish, entry.Language, entry.Condition)
			writes = append(writes, mongo.NewInsertOneModel().SetDocument(entry))
		}

		// append finish-specific value snapshot
		snapshot := priceEntryForFinish(updatedCard.Prices, entry.Finish)
		snapshot.Date = now
		writes = append(writes, valueHistoryAppend(entry.ID, snapshot, now))
	}
	fmt.Println()

	return invColl.BulkWriteInventory(writes)
}

func updateSet(client StorageClient, setCode string, updatedSet *Set) error {

	if updatedSet == nil {
		return fmt.Errorf("set %s is not known to Scryfall", setCode)
	}

	if setCode != updatedSet.Code {
		return errors.New("set code mismatch between stored set and updated set")
	}

	setscoll := client.getSetsCollection()

	// fetch set from database for its price history/created timestamp; a
	// zero-value Set{} (not found - this is a brand-new set) is fine to
	// build on, UpsertSet below will insert it.
	storedSet, _ := setscoll.FindSetByCode(setCode)

	owned, err := client.ownedCards(bson.D{{"set", updatedSet.Code}}, false)
	if err != nil || len(owned) == 0 {
		return fmt.Errorf("fetching set stats was not possible for set %s", setCode)
	}

	var eur, eurfoil, usd, usdfoil float64
	for _, c := range owned {
		eur += c.Prices.Eur * float64(c.Count)
		usd += c.Prices.Usd * float64(c.Count)
		eurfoil += c.Prices.EurFoil * float64(c.CountFoil)
		usdfoil += c.Prices.UsdFoil * float64(c.CountFoil)
		// Etched cards have no dedicated history slot on sets/total, fold
		// their value into the foil bucket as the closest analogue.
		usdfoil += c.Prices.UsdEtched * float64(c.CountEtched)
	}

	priceEntry := PriceEntry{
		Date:    bson.NewDateTimeFromTime(time.Now()),
		Eur:     eur,
		EurFoil: eurfoil,
		Usd:     usd,
		UsdFoil: usdfoil,
	}

	// extend set price list with new value entry
	updatedSet.PriceList = append(storedSet.PriceList, priceEntry)

	// set timestamp
	updatedSet.Created = storedSet.Created
	updatedSet.Updated = bson.NewDateTimeFromTime(time.Now())

	if err := setscoll.UpsertSet(updatedSet); err != nil {
		printError("Could not upsert set during update, skipping set update: %s", err)
		return err
	}

	return nil
}

func updateTotal(client StorageClient) error {
	totalcoll := client.getTotalCollection()

	owned, err := client.ownedCards(bson.D{}, false)
	if err != nil {
		printError("Could not update total value of collection: %s", err)
		return err
	}

	var eur, eurfoil, usd, usdfoil float64
	for _, c := range owned {
		eur += c.Prices.Eur * float64(c.Count)
		usd += c.Prices.Usd * float64(c.Count)
		eurfoil += c.Prices.EurFoil * float64(c.CountFoil)
		usdfoil += c.Prices.UsdFoil * float64(c.CountFoil)
		usdfoil += c.Prices.UsdEtched * float64(c.CountEtched)
	}

	t := PriceEntry{
		Date:    bson.NewDateTimeFromTime(time.Now()),
		Eur:     eur,
		EurFoil: eurfoil,
		Usd:     usd,
		UsdFoil: usdfoil,
	}

	total := t.Eur + t.EurFoil
	if getCurrency() != EUR {
		total = t.Usd + t.UsdFoil
	}
	printSuccess("Total collection value is now %s%s", Yellow(getCurrency()), Yellow("%.02f", total))

	err = totalcoll.AddTotal(t)
	if err != nil {
		printError("Could not update total value of collection: %s", err)
		return err
	}

	return nil
}
