package serra

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The interactive part of pickCards / pickInventoryEntries runs
// fuzzyfinder.FindMulti, which needs a real terminal: go-fuzzyfinder v0.9.0
// builds a fresh finder per call, so its UseMockedTerminalV2 cannot be
// injected from here. Only the data loading and the "nothing to pick" paths
// are covered.

func TestFindCardsForPickerProjection(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "1")
	c.TypeLine = "Creature — Angel"
	c.ManaCost = "{3}{W}{W}"
	c.OracleText = "Flying"
	c.Artist = "Douglas Shuler"
	cc := client.getCardsCollection()
	cc.UpsertCard(&c)
	other := testCard("mmq", "1")
	cc.UpsertCard(&other)

	cards, err := cc.findCardsForPicker(bson.D{{"set", "usg"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 {
		t.Fatalf("got %d cards", len(cards))
	}
	got := cards[0]
	if got.ID != c.ID || got.Name != c.Name || got.SetName != c.SetName || got.CollectorNumber != "1" ||
		got.Rarity != "common" || got.TypeLine != c.TypeLine || got.ManaCost != c.ManaCost || got.Prices.Usd != 1 {
		t.Errorf("projected fields missing: %+v", got)
	}
	if got.OracleText != "" || got.Artist != "" || len(got.PriceHistory) != 0 {
		t.Errorf("fields outside pickerProjection were loaded: oracle %q artist %q history %d", got.OracleText, got.Artist, len(got.PriceHistory))
	}
}

func TestPickCardsNothingToPick(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "1")
	client.getCardsCollection().UpsertCard(&c)

	_, err := pickCards(client, "mmq", FinishNonfoil)
	if err == nil || !strings.Contains(err.Error(), "check --set") {
		t.Errorf("err = %v", err)
	}
}

func TestPickInventoryEntriesNothingToPick(t *testing.T) {
	client := testDB(t)
	c2Own(t, client, testCard("usg", "1"), FinishNonfoil, "en", "nm", 1)

	_, err := pickInventoryEntries(client, "mmq")
	if err == nil || !strings.Contains(err.Error(), "no cards in your collection") {
		t.Errorf("err = %v", err)
	}
}
