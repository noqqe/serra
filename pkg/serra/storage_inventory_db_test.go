package serra

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// c1Increment adds amount copies of a nonfoil/en/nm card and fails the test
// on error.
func c1Increment(t *testing.T, coll InventoryCollection, card Card, finish string, amount int64) *InventoryEntry {
	t.Helper()
	entry, err := coll.IncrementInventory(card.ID, card.Set, card.CollectorNumber, finish, DefaultLanguage, DefaultCondition, amount, priceEntryForFinish(card.Prices, finish))
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func TestIncrementInventoryCreatesThenIncrements(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	card := testCard("usg", "17")

	entry := c1Increment(t, coll, card, FinishFoil, 2)
	wantID := inventoryID(card.ID, FinishFoil, DefaultLanguage, DefaultCondition)
	if entry.ID != wantID {
		t.Errorf("ID = %q, want %q", entry.ID, wantID)
	}
	if entry.Count != 2 || entry.CardID != card.ID || entry.Set != "usg" || entry.CollectorNumber != "17" ||
		entry.Finish != FinishFoil || entry.Language != DefaultLanguage || entry.Condition != DefaultCondition {
		t.Errorf("created entry = %+v", entry)
	}
	if len(entry.ValueHistory) != 1 || entry.ValueHistory[0].Usd != card.Prices.UsdFoil {
		t.Errorf("value history = %+v, want foil snapshot", entry.ValueHistory)
	}
	if entry.Created == 0 || entry.Updated == 0 {
		t.Errorf("timestamps not set: %+v", entry)
	}
	created := entry.Created

	// Incrementing again bumps the count, keeps history and created.
	card.Prices.UsdFoil = 50
	entry = c1Increment(t, coll, card, FinishFoil, 3)
	if entry.Count != 5 {
		t.Errorf("count = %d, want 5", entry.Count)
	}
	if len(entry.ValueHistory) != 1 || entry.ValueHistory[0].Usd != 2 {
		t.Errorf("history changed on increment: %+v", entry.ValueHistory)
	}
	if entry.Created != created {
		t.Errorf("created changed from %v to %v", created, entry.Created)
	}

	// A different finish is a separate entry.
	other := c1Increment(t, coll, card, FinishNonfoil, 1)
	if other.ID == entry.ID || other.Count != 1 {
		t.Errorf("nonfoil entry = %+v, want separate entry with count 1", other)
	}

	// Negative amounts decrement.
	entry = c1Increment(t, coll, card, FinishFoil, -4)
	if entry.Count != 1 {
		t.Errorf("count after -4 = %d, want 1", entry.Count)
	}
}

func TestUpsertMigratedEntryReplaces(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()

	entry := InventoryEntry{
		ID: "x|nonfoil|en|nm", CardID: "x", Set: "usg", CollectorNumber: "1",
		Finish: FinishNonfoil, Language: "en", Condition: "nm", Count: 4,
		ValueHistory: []PriceEntry{{Usd: 1}, {Usd: 2}},
	}
	if err := coll.upsertMigratedEntry(&entry); err != nil {
		t.Fatal(err)
	}
	got, err := coll.FindInventoryEntry(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 4 || len(got.ValueHistory) != 2 {
		t.Errorf("inserted = %+v", got)
	}

	// Re-running replaces outright instead of accumulating.
	entry.Count = 1
	entry.ValueHistory = []PriceEntry{{Usd: 9}}
	if err := coll.upsertMigratedEntry(&entry); err != nil {
		t.Fatal(err)
	}
	got, err = coll.FindInventoryEntry(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 1 || len(got.ValueHistory) != 1 || got.ValueHistory[0].Usd != 9 {
		t.Errorf("replaced = %+v", got)
	}
}

func TestSetInventoryCount(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	entry := c1Increment(t, coll, testCard("usg", "1"), FinishNonfoil, 5)

	if err := coll.SetInventoryCount(entry.ID, 2); err != nil {
		t.Fatal(err)
	}
	got, err := coll.FindInventoryEntry(entry.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 2 {
		t.Errorf("count = %d, want 2", got.Count)
	}
	if got.Updated < entry.Updated {
		t.Errorf("updated went backwards: %v < %v", got.Updated, entry.Updated)
	}

	// Unknown IDs are silently ignored (no upsert).
	if err := coll.SetInventoryCount("missing", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := coll.FindInventoryEntry("missing"); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Errorf("SetInventoryCount created an entry for an unknown id")
	}
}

func TestBulkWriteInventoryAppendsValueHistory(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	a := c1Increment(t, coll, testCard("usg", "1"), FinishNonfoil, 1)
	b := c1Increment(t, coll, testCard("usg", "2"), FinishNonfoil, 1)

	now := bson.NewDateTimeFromTime(fixedTime)
	models := []mongo.WriteModel{
		valueHistoryAppend(a.ID, PriceEntry{Date: now, Usd: 10}, now),
		valueHistoryAppend(b.ID, PriceEntry{Date: now, Usd: 20}, now),
		valueHistoryAppend(a.ID, PriceEntry{Date: now, Usd: 11}, now),
	}
	if err := coll.BulkWriteInventory(models); err != nil {
		t.Fatal(err)
	}

	got, err := coll.FindInventoryEntry(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ValueHistory) != 3 || got.ValueHistory[1].Usd != 10 || got.ValueHistory[2].Usd != 11 {
		t.Errorf("a history = %+v, want initial, 10, 11 in order", got.ValueHistory)
	}
	if got.Updated != now {
		t.Errorf("updated = %v, want %v", got.Updated, now)
	}
	got, err = coll.FindInventoryEntry(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ValueHistory) != 2 || got.ValueHistory[1].Usd != 20 {
		t.Errorf("b history = %+v", got.ValueHistory)
	}

	if err := coll.BulkWriteInventory(nil); err != nil {
		t.Errorf("BulkWriteInventory(nil) = %v, want nil", err)
	}
}

func TestRemoveInventoryEntry(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	entry := c1Increment(t, coll, testCard("usg", "1"), FinishNonfoil, 1)

	if err := coll.RemoveInventoryEntry(entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := coll.FindInventoryEntry(entry.ID); !errors.Is(err, mongo.ErrNoDocuments) {
		t.Errorf("entry still present after removal (err %v)", err)
	}
	// Removing something absent is fine.
	if err := coll.RemoveInventoryEntry(entry.ID); err != nil {
		t.Errorf("second removal = %v, want nil", err)
	}
}

func TestFindInventoryEntry(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	entry := c1Increment(t, coll, testCard("usg", "1"), FinishEtched, 2)

	got, err := coll.FindInventoryEntry(entry.ID)
	if err != nil || got.Count != 2 || got.Finish != FinishEtched {
		t.Errorf("FindInventoryEntry = %+v, %v", got, err)
	}
	got, err = coll.FindInventoryEntry("nope")
	if !errors.Is(err, mongo.ErrNoDocuments) || got == nil {
		t.Errorf("missing = %+v, %v; want empty entry, ErrNoDocuments", got, err)
	}
}

func TestFindInventoryEntriesAndWithoutHistory(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	c1Increment(t, coll, testCard("usg", "3"), FinishNonfoil, 1)
	c1Increment(t, coll, testCard("usg", "1"), FinishNonfoil, 1)
	c1Increment(t, coll, testCard("usg", "2"), FinishNonfoil, 1)
	c1Increment(t, coll, testCard("mmq", "1"), FinishNonfoil, 1)

	got, err := coll.FindInventoryEntries(bson.D{{"set", "usg"}}, bson.D{{"collectornumber", 1}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].CollectorNumber != "2" {
		t.Errorf("paginated = %+v, want just usg/2", got)
	}
	if len(got[0].ValueHistory) != 1 {
		t.Errorf("FindInventoryEntries dropped value history")
	}

	all, err := coll.FindInventoryEntriesWithoutHistory(bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("got %d entries, want 4", len(all))
	}
	for _, e := range all {
		if len(e.ValueHistory) != 0 {
			t.Errorf("entry %s still carries value history", e.ID)
		}
		if e.Count != 1 {
			t.Errorf("entry %s count = %d, want 1", e.ID, e.Count)
		}
	}

	none, err := coll.FindInventoryEntriesWithoutHistory(bson.D{{"set", "nope"}})
	if err != nil || len(none) != 0 {
		t.Errorf("no match = %v, %v", none, err)
	}
}

func TestFindInventoryEntriesFatalOnQueryError(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()

	stderr := expectFatal(t, func() {
		coll.FindInventoryEntries(bson.D{{"$bogus", 1}}, bson.D{}, 0, 0)
	})
	if !strings.Contains(stderr, "Could not query inventory data") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestFindInventoryEntriesBySetAndCollectorNumber(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	card := testCard("usg", "17")
	c1Increment(t, coll, card, FinishNonfoil, 1)
	c1Increment(t, coll, card, FinishFoil, 2)
	if _, err := coll.IncrementInventory(card.ID, "usg", "17", FinishNonfoil, "de", "lp", 1, PriceEntry{}); err != nil {
		t.Fatal(err)
	}
	c1Increment(t, coll, testCard("usg", "18"), FinishNonfoil, 1)

	got, err := coll.FindInventoryEntriesBySetAndCollectorNumber("usg", "17")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Errorf("got %d entries, want 3 variants of usg/17", len(got))
	}
	for _, e := range got {
		if e.CollectorNumber != "17" {
			t.Errorf("unexpected entry %+v", e)
		}
	}
}

func TestDistinctCollectorNumbers(t *testing.T) {
	client := testDB(t)
	coll := client.getInventoryCollection()
	c1Increment(t, coll, testCard("usg", "17"), FinishNonfoil, 1)
	c1Increment(t, coll, testCard("usg", "17"), FinishFoil, 1)
	c1Increment(t, coll, testCard("usg", "5"), FinishNonfoil, 1)
	c1Increment(t, coll, testCard("mmq", "9"), FinishNonfoil, 1)

	got, err := coll.DistinctCollectorNumbers("usg")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if strings.Join(got, ",") != "17,5" {
		t.Errorf("got %v, want [17 5]", got)
	}

	got, err = coll.DistinctCollectorNumbers("none")
	if err != nil || len(got) != 0 {
		t.Errorf("unknown set = %v, %v", got, err)
	}
}
