package serra

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// bOwned builds an owned card from testCard with the given counts.
func bOwned(set, number string, count, foil, etched int64) OwnedCard {
	return OwnedCard{Card: testCard(set, number), Count: count, CountFoil: foil, CountEtched: etched}
}

func bNames(cards []OwnedCard) []string {
	names := make([]string, len(cards))
	for i, c := range cards {
		names[i] = c.Name
	}
	return names
}

func TestInventoryFilterFor(t *testing.T) {
	tests := []struct {
		name string
		in   bson.D
		want bson.D
	}{
		{"empty", bson.D{}, bson.D{}},
		{"nil", nil, bson.D{}},
		{"only card fields", bson.D{{Key: "rarity", Value: "rare"}, {Key: "name", Value: "x"}}, bson.D{}},
		{
			"keeps set and collector number in order",
			bson.D{{Key: "collectornumber", Value: "17"}, {Key: "rarity", Value: "rare"}, {Key: "set", Value: "usg"}},
			bson.D{{Key: "collectornumber", Value: "17"}, {Key: "set", Value: "usg"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := inventoryFilterFor(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("inventoryFilterFor(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSortCards(t *testing.T) {
	mk := func(name, number string, usd float64, created int64, count, foil int64) OwnedCard {
		c := bOwned("tst", number, count, foil, 0)
		c.Name = name
		c.Prices.Usd = usd
		c.Created = bson.DateTime(created)
		return c
	}
	base := func() []OwnedCard {
		return []OwnedCard{
			mk("Charlie", "100", 5, 300, 1, 0),
			mk("Alpha", "2", 10, 100, 1, 3),
			mk("Bravo", "10a", 1, 200, 2, 0),
		}
	}

	tests := []struct {
		sortBy string
		want   []string
	}{
		{"value", []string{"Bravo", "Charlie", "Alpha"}},
		// numeric, not lexical: 2 < 10a < 100
		{"number", []string{"Alpha", "Bravo", "Charlie"}},
		{"added", []string{"Alpha", "Bravo", "Charlie"}},
		// count + foil: Charlie 1, Bravo 2, Alpha 4
		{"count", []string{"Charlie", "Bravo", "Alpha"}},
		{"name", []string{"Alpha", "Bravo", "Charlie"}},
		{"", []string{"Alpha", "Bravo", "Charlie"}},
		{"unknown", []string{"Alpha", "Bravo", "Charlie"}},
	}
	for _, tt := range tests {
		t.Run(tt.sortBy, func(t *testing.T) {
			cards := base()
			sortCards(cards, tt.sortBy)
			if got := bNames(cards); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("sortCards(%q) = %v, want %v", tt.sortBy, got, tt.want)
			}
		})
	}

	// Etched copies count too: a card owned only as etched must not sort
	// as if it were owned zero times.
	t.Run("count includes etched", func(t *testing.T) {
		nonfoil := bOwned("tst", "1", 2, 0, 0)
		nonfoil.Name = "Nonfoil"
		etchedOnly := bOwned("tst", "2", 0, 0, 3)
		etchedOnly.Name = "Etched"
		cards := []OwnedCard{etchedOnly, nonfoil}
		sortCards(cards, "count")
		if got, want := bNames(cards), []string{"Nonfoil", "Etched"}; !reflect.DeepEqual(got, want) {
			t.Errorf("sortCards(count) = %v, want %v", got, want)
		}
	})

	t.Run("empty", func(t *testing.T) {
		sortCards(nil, "value") // must not panic
	})
}

func TestPaginateCards(t *testing.T) {
	cards := []OwnedCard{bOwned("a", "1", 1, 0, 0), bOwned("a", "2", 1, 0, 0), bOwned("a", "3", 1, 0, 0), bOwned("a", "4", 1, 0, 0)}
	numbers := func(cs []OwnedCard) []string {
		out := []string{}
		for _, c := range cs {
			out = append(out, c.CollectorNumber)
		}
		return out
	}

	tests := []struct {
		name        string
		skip, limit int64
		want        []string
	}{
		{"no pagination", 0, 0, []string{"1", "2", "3", "4"}},
		{"limit only", 0, 2, []string{"1", "2"}},
		{"skip only", 1, 0, []string{"2", "3", "4"}},
		{"skip and limit", 1, 2, []string{"2", "3"}},
		{"limit beyond end", 2, 10, []string{"3", "4"}},
		{"skip equals len", 4, 0, []string{}},
		{"skip beyond len", 5, 1, []string{}},
		{"limit exactly to end", 2, 2, []string{"3", "4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := numbers(paginateCards(cards, tt.skip, tt.limit))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("paginateCards(skip=%d, limit=%d) = %v, want %v", tt.skip, tt.limit, got, tt.want)
			}
		})
	}

	t.Run("empty input", func(t *testing.T) {
		if got := paginateCards(nil, 0, 5); len(got) != 0 {
			t.Errorf("got %d cards, want 0", len(got))
		}
	})
}

func TestShowCardList(t *testing.T) {
	a := bOwned("usg", "17", 2, 1, 0) // 2*1 + 1*2 = 4
	a.Name = "Llanowar Elves"
	a.ScryfallURI = "https://scryfall.com/card/usg/17?utm_source=api"
	b := bOwned("cmr", "5", 0, 0, 2) // 2*3 = 6
	b.Name = "Etched Thing"
	b.ScryfallURI = "https://scryfall.com/card/cmr/5"

	tests := []struct {
		name   string
		cards  []OwnedCard
		detail bool
		want   string
	}{
		{
			"plain",
			[]OwnedCard{a, b},
			false,
			"* 3x Llanowar Elves (usg/17) $1.00\n" +
				"* 2x Etched Thing (cmr/5) $1.00\n" +
				"\nTotal Value: $10.00\n",
		},
		{
			"detail strips utm_source",
			[]OwnedCard{a, b},
			true,
			"* 3x Llanowar Elves (usg/17) $1.00 https://scryfall.com/card/usg/17\n" +
				"* 2x Etched Thing (cmr/5) $1.00 https://scryfall.com/card/cmr/5\n" +
				"\nTotal Value: $10.00\n",
		},
		{"empty", nil, false, "\nTotal Value: $0.00\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _ := captureOutput(t, func() { showCardList(tt.cards, tt.detail) })
			if out != tt.want {
				t.Errorf("output mismatch\ngot:\n%s\nwant:\n%s", out, tt.want)
			}
		})
	}

	t.Run("EUR", func(t *testing.T) {
		t.Setenv("SERRA_CURRENCY", "EUR")
		out, _ := captureOutput(t, func() { showCardList([]OwnedCard{a}, false) })
		// 2*0.5 + 1*1.5
		want := "* 3x Llanowar Elves (usg/17) €0.50\n\nTotal Value: €2.50\n"
		if out != want {
			t.Errorf("output mismatch\ngot:\n%s\nwant:\n%s", out, want)
		}
	})
}

func TestShowCardDetails(t *testing.T) {
	day := func(d int) bson.DateTime {
		return bson.NewDateTimeFromTime(time.Date(2024, 3, d, 12, 0, 0, 0, time.UTC))
	}

	t.Run("owned with entries", func(t *testing.T) {
		c := bOwned("usg", "17", 2, 1, 1)
		c.Name = "Llanowar Elves"
		c.ScryfallURI = "https://scryfall.com/card/usg/17?utm_source=api"
		c.Created = day(10)
		c.Entries = []InventoryEntry{
			{Finish: FinishNonfoil, Language: "en", Condition: "nm", ValueHistory: []PriceEntry{{Date: day(1), Usd: 1}}},
			{Finish: FinishFoil, Language: "de", Condition: "lp", ValueHistory: []PriceEntry{{Date: day(2), Usd: 2}}},
		}
		out, _ := captureOutput(t, func() {
			if err := showCardDetails(&c); err != nil {
				t.Errorf("showCardDetails returned %v", err)
			}
		})
		want := "Llanowar Elves (usg/17)\n" +
			"Status: In Inventory\n" +
			"Added: 2024-03-10\n" +
			"Rarity: common\n" +
			"Scryfall: https://scryfall.com/card/usg/17\n" +
			"\nCurrent Values\n" +
			"* Normal: 2x $1.00 (2.00)\n" +
			"* Foil: 1x $2.00 (2.00)\n" +
			"* Etched: 1x $3.00 (3.00)\n" +
			"\nValue History (nonfoil, en, nm)\n" +
			"* 2024-03-01 $1.00\n" +
			"\nValue History (foil, de, lp)\n" +
			"* 2024-03-02 $2.00\n"
		if out != want {
			t.Errorf("output mismatch\ngot:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("not owned falls back to price history per finish", func(t *testing.T) {
		c := OwnedCard{Card: testCard("usg", "17")}
		c.Nonfoil = true
		c.Foil = true
		c.PriceHistory = []PriceEntry{{Date: day(1), Usd: 1, UsdFoil: 4}}
		out, _ := captureOutput(t, func() { showCardDetails(&c) })
		for _, want := range []string{
			"Status: Not in Inventory\n",
			"* Normal: 0x $1.00 (0.00)\n",
			"* Foil: 0x $2.00 (0.00)\n",
			"\nValue History (Nonfoil)\n* 2024-03-01 $1.00\n",
			"\nValue History (Foil)\n* 2024-03-01 $4.00\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q\ngot:\n%s", want, out)
			}
		}
		for _, notWant := range []string{"Added:", "Etched:"} {
			if strings.Contains(out, notWant) {
				t.Errorf("output unexpectedly contains %q\ngot:\n%s", notWant, out)
			}
		}
	})

	t.Run("not owned, foil only, no history section without history", func(t *testing.T) {
		c := OwnedCard{Card: testCard("usg", "17")}
		c.Foil = true
		out, _ := captureOutput(t, func() { showCardDetails(&c) })
		if strings.Contains(out, "Value History") {
			t.Errorf("no price history, but a history section was printed:\n%s", out)
		}

		c.PriceHistory = []PriceEntry{{Date: day(1), Usd: 1, UsdFoil: 4}}
		out, _ = captureOutput(t, func() { showCardDetails(&c) })
		if strings.Contains(out, "(Nonfoil)") || !strings.Contains(out, "(Foil)") {
			t.Errorf("expected only the foil history section:\n%s", out)
		}
	})
}

func TestOwnedCardTotalCount(t *testing.T) {
	if got := bOwned("tst", "1", 1, 2, 4).TotalCount(); got != 7 {
		t.Errorf("TotalCount() = %d, want 7", got)
	}
}
