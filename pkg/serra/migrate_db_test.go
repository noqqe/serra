package serra

import (
	"context"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// c1InsertLegacyDoc stores card in the pre-5.0 shape: Scryfall data plus
// serra_* ownership fields on the same document. extra is merged in last.
func c1InsertLegacyDoc(t *testing.T, client StorageClient, card Card, extra bson.M) {
	t.Helper()
	doc, err := toBsonM(card)
	if err != nil {
		t.Fatal(err)
	}
	delete(doc, "price_history")
	for k, v := range extra {
		doc[k] = v
	}
	if _, err := client.getCardsCollection().InsertOne(context.TODO(), doc); err != nil {
		t.Fatal(err)
	}
}

func TestShowSchemaStatus(t *testing.T) {
	client := testDB(t)

	stdout, _ := captureOutput(t, func() {
		if err := showSchemaStatus(); err != nil {
			t.Errorf("showSchemaStatus = %v", err)
		}
	})
	want := "Database schema version: 1 (assumed, never recorded)\nExpected schema version: 1\n"
	if stdout != want {
		t.Errorf("unrecorded stdout = %q, want %q", stdout, want)
	}

	if err := client.setSchemaVersion(CurrentSchemaVersion); err != nil {
		t.Fatal(err)
	}
	stdout, _ = captureOutput(t, func() { showSchemaStatus() })
	if !strings.HasPrefix(stdout, "Database schema version: 1\n") || strings.Contains(stdout, "Run 'serra migrate'") {
		t.Errorf("recorded stdout = %q", stdout)
	}

	if err := client.setSchemaVersion(CurrentSchemaVersion - 1); err != nil {
		t.Fatal(err)
	}
	stdout, _ = captureOutput(t, func() { showSchemaStatus() })
	if !strings.Contains(stdout, "Run 'serra migrate' to update.") {
		t.Errorf("behind stdout = %q", stdout)
	}
}

func TestShowSchemaStatusLegacy(t *testing.T) {
	client := testDB(t)
	c1InsertLegacyDoc(t, client, testCard("usg", "1"), bson.M{"serra_count": 1})

	stdout, _ := captureOutput(t, func() { showSchemaStatus() })
	if !strings.Contains(stdout, "Ownership data: still in the pre-5.0 format") || !strings.Contains(stdout, "Run 'serra migrate' to update.") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestRunMigrationSplitsLegacyCards(t *testing.T) {
	client := testDB(t)

	created := bson.NewDateTimeFromTime(fixedTime)
	updated := bson.NewDateTimeFromTime(fixedTime.AddDate(0, 1, 0))
	owned := testCard("usg", "17")
	history := []PriceEntry{
		{Date: created, Usd: 1, UsdFoil: 10, Eur: 0.5, EurFoil: 5, UsdEtched: 100},
		{Date: updated, Usd: 2, UsdFoil: 20, Eur: 1, EurFoil: 6, UsdEtched: 200},
	}
	c1InsertLegacyDoc(t, client, owned, bson.M{
		"serra_count":        int64(2),
		"serra_count_foil":   int64(1),
		"serra_count_etched": int64(0),
		"serra_prices":       history,
		"serra_created":      created,
		"serra_updated":      updated,
	})

	// Owned, but no price history recorded: falls back to current prices.
	noHistory := testCard("usg", "18")
	c1InsertLegacyDoc(t, client, noHistory, bson.M{"serra_count_etched": int64(3)})

	// A cache-only card (nothing owned) and an already-migrated card.
	c1InsertLegacyDoc(t, client, testCard("usg", "19"), bson.M{"serra_count": int64(0)})
	c1SeedCards(t, client.getCardsCollection(), testCard("usg", "20"))

	stdout, _ := captureOutput(t, func() {
		if err := runMigration(); err != nil {
			t.Errorf("runMigration = %v", err)
		}
	})
	if !strings.Contains(stdout, "Migration finished: 2 cards, 3 inventory entries") {
		t.Errorf("stdout = %q", stdout)
	}

	inv := client.getInventoryCollection()
	nonfoil, err := inv.FindInventoryEntry(inventoryID(owned.ID, FinishNonfoil, DefaultLanguage, DefaultCondition))
	if err != nil {
		t.Fatal(err)
	}
	if nonfoil.Count != 2 || nonfoil.CardID != owned.ID || nonfoil.Set != "usg" || nonfoil.CollectorNumber != "17" ||
		nonfoil.Language != DefaultLanguage || nonfoil.Condition != DefaultCondition {
		t.Errorf("nonfoil entry = %+v", nonfoil)
	}
	if nonfoil.Created != created || nonfoil.Updated != updated {
		t.Errorf("timestamps = %v/%v, want %v/%v", nonfoil.Created, nonfoil.Updated, created, updated)
	}
	if len(nonfoil.ValueHistory) != 2 || nonfoil.ValueHistory[0].Usd != 1 || nonfoil.ValueHistory[1].Usd != 2 ||
		nonfoil.ValueHistory[1].Eur != 1 || nonfoil.ValueHistory[1].UsdFoil != 0 || nonfoil.ValueHistory[0].Date != created {
		t.Errorf("nonfoil history = %+v", nonfoil.ValueHistory)
	}

	foil, err := inv.FindInventoryEntry(inventoryID(owned.ID, FinishFoil, DefaultLanguage, DefaultCondition))
	if err != nil {
		t.Fatal(err)
	}
	if foil.Count != 1 || len(foil.ValueHistory) != 2 || foil.ValueHistory[1].Usd != 20 || foil.ValueHistory[1].Eur != 6 {
		t.Errorf("foil entry = %+v", foil)
	}
	if _, err := inv.FindInventoryEntry(inventoryID(owned.ID, FinishEtched, DefaultLanguage, DefaultCondition)); err == nil {
		t.Error("etched entry created for a zero count")
	}

	etched, err := inv.FindInventoryEntry(inventoryID(noHistory.ID, FinishEtched, DefaultLanguage, DefaultCondition))
	if err != nil {
		t.Fatal(err)
	}
	if etched.Count != 3 || len(etched.ValueHistory) != 1 || etched.ValueHistory[0].Usd != noHistory.Prices.UsdEtched {
		t.Errorf("etched entry = %+v", etched)
	}
	if etched.Created == 0 || etched.Updated == 0 {
		t.Errorf("missing legacy timestamps did not fall back to now: %+v", etched)
	}

	n, err := inv.CountDocuments(context.TODO(), bson.M{})
	if err != nil || n != 3 {
		t.Errorf("inventory holds %d entries (%v), want 3", n, err)
	}

	// Migrated cards lose their legacy fields and gain a price snapshot.
	var raw bson.M
	if err := client.getCardsCollection().FindOne(context.TODO(), bson.M{"_id": owned.ID}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	for _, f := range legacyOwnershipFields {
		if _, ok := raw[f]; ok {
			t.Errorf("legacy field %s left on migrated card", f)
		}
	}
	card, err := client.getCardsCollection().FindCardByID(owned.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(card.PriceHistory) != 1 || card.Name != owned.Name {
		t.Errorf("migrated card = name %q history %+v", card.Name, card.PriceHistory)
	}

	// Schema migrations ran afterwards and recorded the version.
	if v, recorded, _ := client.getSchemaVersion(); v != CurrentSchemaVersion || !recorded {
		t.Errorf("schema version = %d (recorded %v)", v, recorded)
	}
}

func TestRunMigrationIsIdempotent(t *testing.T) {
	client := testDB(t)
	card := testCard("usg", "17")
	c1InsertLegacyDoc(t, client, card, bson.M{
		"serra_count":  int64(2),
		"serra_prices": []PriceEntry{{Usd: 1}},
	})

	captureOutput(t, func() { runMigration() })

	// The user keeps using serra between runs.
	inv := client.getInventoryCollection()
	id := inventoryID(card.ID, FinishNonfoil, DefaultLanguage, DefaultCondition)
	now := bson.NewDateTimeFromTime(fixedTime)
	if err := inv.BulkWriteInventory([]mongo.WriteModel{valueHistoryAppend(id, PriceEntry{Usd: 5}, now)}); err != nil {
		t.Fatal(err)
	}

	stdout, _ := captureOutput(t, func() {
		if err := runMigration(); err != nil {
			t.Errorf("second runMigration = %v", err)
		}
	})
	if !strings.Contains(stdout, "Migration finished: 0 cards, 0 inventory entries") {
		t.Errorf("second run stdout = %q", stdout)
	}

	entry, err := inv.FindInventoryEntry(id)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Count != 2 || len(entry.ValueHistory) != 2 || entry.ValueHistory[1].Usd != 5 {
		t.Errorf("entry after re-run = %+v, want count 2 with accumulated history kept", entry)
	}
}

// A database whose legacy cards are all cache-only (zero counts) has nothing
// to convert, but the serra_* fields must still go - otherwise
// hasLegacyOwnershipData keeps telling the user to run 'serra migrate'.
func TestRunMigrationClearsUnownedLegacyCards(t *testing.T) {
	client := testDB(t)
	c1InsertLegacyDoc(t, client, testCard("usg", "1"), bson.M{
		"serra_count":      int64(0),
		"serra_count_foil": int64(0),
		"serra_prices":     []PriceEntry{{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 1}},
	})
	c1InsertLegacyDoc(t, client, testCard("usg", "2"), bson.M{"serra_created": bson.NewDateTimeFromTime(fixedTime)})

	if !client.hasLegacyOwnershipData() {
		t.Fatal("precondition: seeded database should look legacy")
	}

	stdout, _ := captureOutput(t, func() {
		if err := runMigration(); err != nil {
			t.Errorf("runMigration = %v", err)
		}
	})
	if !strings.Contains(stdout, "2 unowned cards cleaned up") {
		t.Errorf("stdout = %q, want 2 unowned cards cleaned up", stdout)
	}

	if client.hasLegacyOwnershipData() {
		t.Error("database still looks legacy after migrating")
	}
	n, err := client.getCardsCollection().CountDocuments(context.TODO(), bson.M{"serra_prices": bson.M{"$exists": true}})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d card(s) still carry serra_prices", n)
	}
	if count, _ := client.getInventoryCollection().CountDocuments(context.TODO(), bson.M{}); count != 0 {
		t.Errorf("inventory has %d entries, want none for unowned cards", count)
	}
}

// Cards that still own copies keep their legacy fields: they are cleared
// only once their conversion succeeded, never by the unowned cleanup.
func TestClearUnownedLegacyFieldsKeepsOwnedCards(t *testing.T) {
	client := testDB(t)
	c1InsertLegacyDoc(t, client, testCard("usg", "1"), bson.M{"serra_count": int64(0)})
	c1InsertLegacyDoc(t, client, testCard("usg", "2"), bson.M{"serra_count_foil": int64(1)})
	c1SeedCards(t, client.getCardsCollection(), testCard("usg", "3"))

	n, err := client.getCardsCollection().clearUnownedLegacyFields()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("cleared %d documents, want 1", n)
	}
	owned, _ := client.getCardsCollection().CountDocuments(context.TODO(), bson.M{"serra_count_foil": int64(1)})
	if owned != 1 {
		t.Error("owned legacy card lost its serra_count_foil field")
	}
}
