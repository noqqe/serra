package serra

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// c1SeedCards upserts the given cards and fails the test on error.
func c1SeedCards(t *testing.T, coll CardsCollection, cards ...Card) {
	t.Helper()
	for i := range cards {
		if err := coll.UpsertCard(&cards[i]); err != nil {
			t.Fatalf("seeding card %s: %v", cards[i].ID, err)
		}
	}
}

func TestUpsertCardInsertsAndAppendsPriceHistory(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	card := testCard("usg", "17")
	if err := coll.UpsertCard(&card); err != nil {
		t.Fatal(err)
	}

	got, err := coll.FindCardByID(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != card.Name || got.Set != "usg" || got.CollectorNumber != "17" {
		t.Errorf("stored card = %+v, want name/set/number of %+v", got, card)
	}
	if len(got.PriceHistory) != 1 {
		t.Fatalf("price history length = %d, want 1", len(got.PriceHistory))
	}
	if got.PriceHistory[0].Usd != 1 || got.PriceHistory[0].UsdFoil != 2 {
		t.Errorf("first snapshot = %+v, want card's prices", got.PriceHistory[0])
	}
	// The snapshot is dated at upsert time, not with the card's price date.
	if got.PriceHistory[0].Date == card.Prices.Date {
		t.Errorf("snapshot date was not set to the upsert time")
	}

	// Second upsert with new prices replaces the data, appends to history.
	card.Prices.Usd = 5
	card.Name = "Renamed"
	if err := coll.UpsertCard(&card); err != nil {
		t.Fatal(err)
	}
	got, err = coll.FindCardByID(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Renamed" || got.Prices.Usd != 5 {
		t.Errorf("card not updated: name %q usd %v", got.Name, got.Prices.Usd)
	}
	if len(got.PriceHistory) != 2 {
		t.Fatalf("price history length = %d, want 2", len(got.PriceHistory))
	}
	if got.PriceHistory[0].Usd != 1 || got.PriceHistory[1].Usd != 5 {
		t.Errorf("history = %+v, want usd 1 then 5", got.PriceHistory)
	}
}

func TestUpsertCardIgnoresIncomingPriceHistory(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	card := testCard("usg", "1")
	card.PriceHistory = []PriceEntry{{Usd: 99}, {Usd: 98}}
	c1SeedCards(t, coll, card)

	got, err := coll.FindCardByID(card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PriceHistory) != 1 || got.PriceHistory[0].Usd != 1 {
		t.Errorf("history = %+v, want only the fresh snapshot", got.PriceHistory)
	}
}

func TestUpsertCardMergesIntoExistingDocument(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	card := testCard("usg", "2")
	if _, err := coll.InsertOne(context.TODO(), bson.M{"_id": card.ID, "serra_count": 3}); err != nil {
		t.Fatal(err)
	}
	c1SeedCards(t, coll, card)

	var raw bson.M
	if err := coll.FindOne(context.TODO(), bson.M{"_id": card.ID}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if raw["serra_count"] == nil {
		t.Errorf("merge dropped existing field serra_count: %v", raw)
	}
	if raw["name"] != card.Name {
		t.Errorf("name = %v, want %q", raw["name"], card.Name)
	}
}

func TestClearLegacyFields(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	doc := bson.M{"_id": "legacy", "name": "Old Card"}
	for _, f := range legacyOwnershipFields {
		doc[f] = 1
	}
	if _, err := coll.InsertOne(context.TODO(), doc); err != nil {
		t.Fatal(err)
	}

	if err := coll.clearLegacyFields("legacy"); err != nil {
		t.Fatal(err)
	}

	var raw bson.M
	if err := coll.FindOne(context.TODO(), bson.M{"_id": "legacy"}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	for _, f := range legacyOwnershipFields {
		if _, ok := raw[f]; ok {
			t.Errorf("legacy field %s still present", f)
		}
	}
	if raw["name"] != "Old Card" {
		t.Errorf("non-legacy field was touched: %v", raw)
	}

	// Clearing a card that does not exist is not an error.
	if err := coll.clearLegacyFields("missing"); err != nil {
		t.Errorf("clearLegacyFields(missing) = %v, want nil", err)
	}
}

func TestUpsertCardsBatches(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	// More than one batch of 500.
	cards := make([]Card, 501)
	for i := range cards {
		cards[i] = testCard("big", fmt.Sprint(i))
	}
	if err := coll.UpsertCards(cards); err != nil {
		t.Fatal(err)
	}
	n, err := coll.CountDocuments(context.TODO(), bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 501 {
		t.Fatalf("stored %d cards, want 501", n)
	}

	// A second import appends a snapshot to each card's history.
	cards[500].Prices.Usd = 7
	if err := coll.UpsertCards(cards); err != nil {
		t.Fatal(err)
	}
	got, err := coll.FindCardByID(cards[500].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PriceHistory) != 2 || got.PriceHistory[1].Usd != 7 {
		t.Errorf("history = %+v, want two snapshots ending in usd 7", got.PriceHistory)
	}
}

func TestUpsertCardsEmpty(t *testing.T) {
	client := testDB(t)
	if err := client.getCardsCollection().UpsertCards(nil); err != nil {
		t.Errorf("UpsertCards(nil) = %v, want nil", err)
	}
}

func TestFindCardsSortSkipLimit(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	c1SeedCards(t, coll, testCard("abc", "3"), testCard("abc", "1"), testCard("abc", "2"), testCard("xyz", "1"))

	got, err := coll.FindCards(bson.D{{"set", "abc"}}, bson.D{{"collectornumber", 1}}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if nums := c1Numbers(got); nums != "1,2,3" {
		t.Errorf("sorted numbers = %s, want 1,2,3", nums)
	}

	got, err = coll.FindCards(bson.D{{"set", "abc"}}, bson.D{{"collectornumber", -1}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if nums := c1Numbers(got); nums != "2" {
		t.Errorf("skip 1 limit 1 desc = %s, want 2", nums)
	}

	got, err = coll.FindCards(bson.D{{"set", "nope"}}, bson.D{}, 0, 0)
	if err != nil || len(got) != 0 {
		t.Errorf("no match = %v, %v; want empty, nil", got, err)
	}
}

func c1Numbers(cards []Card) string {
	nums := make([]string, len(cards))
	for i, c := range cards {
		nums[i] = c.CollectorNumber
	}
	return strings.Join(nums, ",")
}

func TestFindCardsWithoutHistoryProjectsFieldsAway(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	card := testCard("usg", "5")
	card.OracleText = "Draw a card."
	card.Artist = "Someone"
	card.TypeLine = "Instant"
	c1SeedCards(t, coll, card)

	got, err := coll.FindCardsWithoutHistory(bson.D{{"_id", card.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d cards, want 1", len(got))
	}
	c := got[0]
	if len(c.PriceHistory) != 0 {
		t.Errorf("price history not projected away: %v", c.PriceHistory)
	}
	if c.OracleText != "" {
		t.Errorf("oracle text not projected away: %q", c.OracleText)
	}
	if c.Name != card.Name || c.Artist != "Someone" || c.TypeLine != "Instant" || c.Prices.Usd != 1 {
		t.Errorf("summary fields missing: %+v", c)
	}
}

func TestFindCardsReportsQueryErrors(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()

	var got []Card
	var err error
	_, stderr := captureOutput(t, func() {
		got, err = coll.FindCards(bson.D{{"$bogus", 1}}, bson.D{}, 0, 0)
	})
	if err == nil {
		t.Fatal("expected an error for an invalid filter")
	}
	if got == nil || len(got) != 0 {
		t.Errorf("got %v, want empty non-nil slice", got)
	}
	if !strings.Contains(stderr, "Could not query data") {
		t.Errorf("stderr = %q, want query error", stderr)
	}
}

func TestFindCardByCollectorNumber(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()
	c1SeedCards(t, coll, testCard("usg", "17"), testCard("usg", "18"))

	got, err := coll.FindCardByCollectorNumber("usg", "18")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "id-usg-18" {
		t.Errorf("got %s, want id-usg-18", got.ID)
	}

	_, err = coll.FindCardByCollectorNumber("usg", "99")
	if err == nil || err.Error() != "Card not found" {
		t.Errorf("missing card err = %v, want Card not found", err)
	}
}

func TestFindCardByID(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()
	c1SeedCards(t, coll, testCard("usg", "17"))

	got, err := coll.FindCardByID("id-usg-17")
	if err != nil || got.CollectorNumber != "17" {
		t.Errorf("FindCardByID = %+v, %v", got, err)
	}

	got, err = coll.FindCardByID("nope")
	if !errors.Is(err, mongo.ErrNoDocuments) {
		t.Errorf("missing err = %v, want ErrNoDocuments", err)
	}
	if got == nil {
		t.Error("missing card returned nil pointer, want empty card")
	}
}

func TestFindCardsByIDs(t *testing.T) {
	client := testDB(t)
	coll := client.getCardsCollection()
	c1SeedCards(t, coll, testCard("usg", "1"), testCard("usg", "2"), testCard("usg", "3"))

	got, err := coll.FindCardsByIDs([]string{"id-usg-1", "id-usg-3", "id-missing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d cards, want 2", len(got))
	}
	if got["id-usg-1"].CollectorNumber != "1" || got["id-usg-3"].CollectorNumber != "3" {
		t.Errorf("map = %v", got)
	}

	got, err = coll.FindCardsByIDs([]string{})
	if err != nil || len(got) != 0 {
		t.Errorf("empty ids = %v, %v", got, err)
	}
}
