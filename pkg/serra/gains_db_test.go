package serra

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// c2OwnWithHistory owns card and gives its inventory entry the given USD
// value history (oldest first).
func c2OwnWithHistory(t *testing.T, client StorageClient, card Card, usd ...float64) {
	t.Helper()
	card.Prices.Usd = usd[0]
	e := c2Own(t, client, card, FinishNonfoil, "en", "nm", 1)
	var writes []mongo.WriteModel
	for i, v := range usd[1:] {
		d := bson.NewDateTimeFromTime(fixedTime.Add(time.Duration(i+1) * 24 * time.Hour))
		writes = append(writes, valueHistoryAppend(e.ID, PriceEntry{Date: d, Usd: v}, d))
	}
	if err := client.getInventoryCollection().BulkWriteInventory(writes); err != nil {
		t.Fatal(err)
	}
}

func c2Lines(out, section string) []string {
	parts := strings.SplitN(out, "\nSets\n", 2)
	block := parts[0]
	if section == "Sets" {
		block = parts[1]
	}
	var lines []string
	for _, l := range strings.Split(block, "\n") {
		if strings.Contains(l, "%") {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	return lines
}

func TestGains(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)

	up := testCard("usg", "1")
	up.Name = "Riser"
	down := testCard("usg", "2")
	down.Name = "Faller"
	cheap := testCard("usg", "3")
	cheap.Name = "Penny"
	c2OwnWithHistory(t, client, up, 10, 15, 20)
	c2OwnWithHistory(t, client, down, 10, 8, 5)
	c2OwnWithHistory(t, client, cheap, 0.1, 0.5)
	c2SeedSet(t, client, Set{ID: "s1", Code: "usg", Name: "Urza's Saga", PriceList: []PriceEntry{{Usd: 100}, {Usd: 150}}})

	t.Run("tops since beginning", func(t *testing.T) {
		out, _ := captureOutput(t, func() { Gains(1, -1) })
		cards := c2Lines(out, "Cards")
		want := []string{"+100% Riser (usg/1) ($10.00->$20.00)", "-50% Faller (usg/2) ($10.00->$5.00)"}
		if strings.Join(cards, "|") != strings.Join(want, "|") {
			t.Errorf("cards = %q, want %q (Penny is below the limit)", cards, want)
		}
		sets := c2Lines(out, "Sets")
		if len(sets) != 1 || sets[0] != "+50% Urza's Saga (usg) ($100.00->$150.00)" {
			t.Errorf("sets = %q", sets)
		}
	})

	t.Run("flops", func(t *testing.T) {
		out, _ := captureOutput(t, func() { Gains(1, 1) })
		cards := c2Lines(out, "Cards")
		if len(cards) != 2 || !strings.HasPrefix(cards[0], "-50% Faller") {
			t.Errorf("flops cards = %q", cards)
		}
	})

	t.Run("no limit includes cheap cards", func(t *testing.T) {
		out, _ := captureOutput(t, func() { Gains(0, -1) })
		cards := c2Lines(out, "Cards")
		if len(cards) != 3 || !strings.HasPrefix(cards[0], "+400% Penny") {
			t.Errorf("cards = %q", cards)
		}
	})

	t.Run("since last update", func(t *testing.T) {
		c2ResetFlags(t)
		sinceLastUpdate = true
		out, _ := captureOutput(t, func() { Gains(1, -1) })
		cards := c2Lines(out, "Cards")
		want := []string{"+33% Riser (usg/1) ($15.00->$20.00)", "-38% Faller (usg/2) ($8.00->$5.00)"}
		if strings.Join(cards, "|") != strings.Join(want, "|") {
			t.Errorf("cards = %q, want %q", cards, want)
		}
	})

	t.Run("all cards uses price history", func(t *testing.T) {
		c2ResetFlags(t)
		allCards = true
		// Every card's price_history holds one snapshot per upsert; add a
		// second, higher one for an unowned card.
		unowned := testCard("usg", "99")
		unowned.Name = "Unowned"
		unowned.Prices.Usd = 2
		cc := client.getCardsCollection()
		cc.UpsertCard(&unowned)
		unowned.Prices.Usd = 6
		cc.UpsertCard(&unowned)

		out, _ := captureOutput(t, func() { Gains(1, -1) })
		cards := c2Lines(out, "Cards")
		if len(cards) == 0 || !strings.HasPrefix(cards[0], "+200% Unowned (usg/99)") {
			t.Errorf("cards = %q", cards)
		}
	})
}

func TestGainsTruncatesToTop20(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	for i := 0; i < 25; i++ {
		c := testCard("usg", string(rune('a'+i)))
		c2OwnWithHistory(t, client, c, 10, float64(11+i))
	}
	out, _ := captureOutput(t, func() { Gains(0, -1) })
	if n := len(c2Lines(out, "Cards")); n != 20 {
		t.Errorf("got %d card lines, want 20", n)
	}
}
