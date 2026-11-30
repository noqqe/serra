package serra

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// c2ResetFlags puts the cobra flag globals the command flows read into a
// known state for the test and restores the previous values afterwards.
func c2ResetFlags(t *testing.T) {
	t.Helper()
	saved := struct {
		foil, etched, unique, allCards, sinceBeginning, sinceLastUpdate bool
		language, condition, artist, color                              string
		count, cmc                                                      int64
	}{foil, etched, unique, allCards, sinceBeginning, sinceLastUpdate, language, condition, artist, color, count, cmc}
	t.Cleanup(func() {
		foil, etched, unique, allCards = saved.foil, saved.etched, saved.unique, saved.allCards
		sinceBeginning, sinceLastUpdate = saved.sinceBeginning, saved.sinceLastUpdate
		language, condition, artist, color = saved.language, saved.condition, saved.artist, saved.color
		count, cmc = saved.count, saved.cmc
	})
	foil, etched, unique, allCards = false, false, false, false
	sinceBeginning, sinceLastUpdate = true, false
	language, condition, artist, color = DefaultLanguage, DefaultCondition, "", ""
	count, cmc = 0, -1
}

// c2Own caches card and adds n copies of the given variant to the inventory.
func c2Own(t *testing.T, client StorageClient, card Card, finish, lang, cond string, n int64) *InventoryEntry {
	t.Helper()
	if err := client.getCardsCollection().UpsertCard(&card); err != nil {
		t.Fatalf("UpsertCard: %v", err)
	}
	e, err := client.getInventoryCollection().IncrementInventory(card.ID, card.Set, card.CollectorNumber, finish, lang, cond, n, priceEntryForFinish(card.Prices, finish))
	if err != nil {
		t.Fatalf("IncrementInventory: %v", err)
	}
	return e
}

func c2Names(cards []OwnedCard) []string {
	names := make([]string, len(cards))
	for i, c := range cards {
		names[i] = c.Name
	}
	return names
}

func TestOwnedCardsAggregatesVariants(t *testing.T) {
	client := testDB(t)
	a := testCard("usg", "1")
	b := testCard("usg", "2")
	notOwned := testCard("usg", "3")
	client.getCardsCollection().UpsertCard(&notOwned)

	c2Own(t, client, a, FinishNonfoil, "en", "nm", 2)
	c2Own(t, client, a, FinishNonfoil, "de", "lp", 1)
	c2Own(t, client, a, FinishFoil, "en", "nm", 3)
	c2Own(t, client, a, FinishEtched, "en", "nm", 4)
	c2Own(t, client, b, FinishNonfoil, "en", "nm", 1)

	owned, err := OwnedCards(bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 2 {
		t.Fatalf("got %d owned cards, want 2 (unowned cards must be excluded): %v", len(owned), c2Names(owned))
	}
	var got *OwnedCard
	for i := range owned {
		if owned[i].ID == a.ID {
			got = &owned[i]
		}
	}
	if got == nil {
		t.Fatal("card a missing")
	}
	if got.Count != 3 || got.CountFoil != 3 || got.CountEtched != 4 {
		t.Errorf("counts = %d/%d/%d, want 3/3/4", got.Count, got.CountFoil, got.CountEtched)
	}
	if len(got.Entries) != 4 {
		t.Errorf("entries = %d, want 4", len(got.Entries))
	}
	if got.Created == 0 || got.Updated < got.Created {
		t.Errorf("created/updated not aggregated: %v %v", got.Created, got.Updated)
	}
	// c2Own upserts the card once per variant, each appending a snapshot.
	if len(got.PriceHistory) != 4 {
		t.Errorf("with history: price history len = %d, want 4", len(got.PriceHistory))
	}
	if len(got.Entries[0].ValueHistory) != 1 {
		t.Errorf("with history: value history len = %d, want 1", len(got.Entries[0].ValueHistory))
	}
}

func TestOwnedCardsFilter(t *testing.T) {
	client := testDB(t)
	c2Own(t, client, testCard("usg", "1"), FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, testCard("mmq", "1"), FinishNonfoil, "en", "nm", 1)

	owned, err := OwnedCards(bson.D{{"set", "mmq"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 1 || owned[0].Set != "mmq" {
		t.Errorf("set filter: got %v", c2Names(owned))
	}

	// A filter on a field inventory entries do not carry is applied to cards.
	r := testCard("usg", "2")
	r.Rarity = "rare"
	c2Own(t, client, r, FinishNonfoil, "en", "nm", 1)
	owned, _ = OwnedCards(bson.D{{"rarity", "rare"}})
	if len(owned) != 1 || owned[0].ID != r.ID {
		t.Errorf("rarity filter: got %v", c2Names(owned))
	}
}

func TestOwnedCardsEmpty(t *testing.T) {
	testDB(t)
	owned, err := OwnedCards(bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 0 {
		t.Errorf("got %d cards from empty db", len(owned))
	}
}

func TestOwnedCardsWithoutHistory(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "1")
	c.OracleText = "Flying"
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 2)

	owned, err := OwnedCardsWithoutHistory(bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 1 {
		t.Fatalf("got %d cards", len(owned))
	}
	o := owned[0]
	if o.Count != 2 || o.Name != c.Name || o.Prices.Usd != 1 {
		t.Errorf("summary fields wrong: %+v", o)
	}
	if len(o.PriceHistory) != 0 || len(o.Entries[0].ValueHistory) != 0 {
		t.Error("history should be left out")
	}
	if o.OracleText != "" {
		t.Error("summaryProjection fields should be left out")
	}
}

func TestFindOwnedCard(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "17")
	c2Own(t, client, c, FinishFoil, "en", "nm", 1)

	got, err := FindOwnedCard("usg", "17")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != c.ID || got.CountFoil != 1 {
		t.Errorf("got %+v", got)
	}

	if _, err := FindOwnedCard("usg", "18"); err == nil {
		t.Error("expected error for card not owned")
	}
}

func TestCardsFilters(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)

	bolt := testCard("lea", "161")
	bolt.Name = "Lightning Bolt"
	bolt.Rarity = "common"
	bolt.OracleText = "Lightning Bolt deals 3 damage to any target."
	bolt.TypeLine = "Instant"
	bolt.Artist = "Christopher Rush"
	bolt.Cmc = 1
	bolt.ColorIdentity = []string{"R"}
	bolt.Legalities.Modern = "legal"
	bolt.Prices.Usd = 5
	bolt.Promo = true

	lotus := testCard("lea", "232")
	lotus.Name = "Black Lotus"
	lotus.Rarity = "rare"
	lotus.OracleText = "Add three mana of any one color."
	lotus.TypeLine = "Artifact"
	lotus.Artist = "Christopher Rush"
	lotus.Cmc = 0
	lotus.Reserved = true
	lotus.Legalities.Modern = "banned"
	lotus.Prices.Usd = 10000

	angel := testCard("usg", "1")
	angel.Name = "Serra Angel"
	angel.Rarity = "uncommon"
	angel.OracleText = "Flying, vigilance"
	angel.TypeLine = "Creature — Angel"
	angel.Artist = "Douglas Shuler"
	angel.Cmc = 5
	angel.ColorIdentity = []string{"W"}
	angel.Legalities.Modern = "legal"
	angel.Prices.Usd = 0.5

	c2Own(t, client, bolt, FinishNonfoil, "en", "nm", 4)
	c2Own(t, client, lotus, FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, angel, FinishFoil, "en", "nm", 2)

	type args struct {
		rarity, set, sortBy, name, oracle, cardType string
		reserved, foil                              bool
		skip, limit                                 int64
		is, isNot, legal                            string
	}
	tests := []struct {
		name  string
		args  args
		setup func()
		want  []string
	}{
		{"all sorted by name", args{}, nil, []string{"Black Lotus", "Lightning Bolt", "Serra Angel"}},
		{"rarity", args{rarity: "rare"}, nil, []string{"Black Lotus"}},
		{"rarity common", args{rarity: "common"}, nil, []string{"Lightning Bolt"}},
		{"rarity uncommon", args{rarity: "uncommon"}, nil, []string{"Serra Angel"}},
		{"rarity mythic", args{rarity: "mythic"}, nil, []string{}},
		{"unknown rarity ignored", args{rarity: "bogus"}, nil, []string{"Black Lotus", "Lightning Bolt", "Serra Angel"}},
		{"set", args{set: "usg"}, nil, []string{"Serra Angel"}},
		{"name regex case-insensitive", args{name: "lot"}, nil, []string{"Black Lotus"}},
		{"oracle", args{oracle: "DAMAGE"}, nil, []string{"Lightning Bolt"}},
		{"type", args{cardType: "creature"}, nil, []string{"Serra Angel"}},
		{"reserved", args{reserved: true}, nil, []string{"Black Lotus"}},
		{"foil", args{foil: true}, nil, []string{"Serra Angel"}},
		{"is", args{is: "promo"}, nil, []string{"Lightning Bolt"}},
		{"isNot", args{isNot: "reserved"}, nil, []string{"Lightning Bolt", "Serra Angel"}},
		{"legal", args{legal: "Modern"}, nil, []string{"Lightning Bolt", "Serra Angel"}},
		{"sort value", args{sortBy: "value"}, nil, []string{"Serra Angel", "Lightning Bolt", "Black Lotus"}},
		{"sort number", args{sortBy: "number"}, nil, []string{"Serra Angel", "Lightning Bolt", "Black Lotus"}},
		{"sort count", args{sortBy: "count"}, nil, []string{"Black Lotus", "Serra Angel", "Lightning Bolt"}},
		{"skip/limit", args{skip: 1, limit: 1}, nil, []string{"Lightning Bolt"}},
		{"artist global", args{}, func() { artist = "rush" }, []string{"Black Lotus", "Lightning Bolt"}},
		{"cmc global", args{}, func() { cmc = 5 }, []string{"Serra Angel"}},
		{"color global", args{}, func() { color = "r" }, []string{"Lightning Bolt"}},
		{"min-count global", args{}, func() { count = 2 }, []string{"Lightning Bolt", "Serra Angel"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c2ResetFlags(t)
			if tt.setup != nil {
				tt.setup()
			}
			a := tt.args
			got := c2Names(Cards(a.rarity, a.set, a.sortBy, a.name, a.oracle, a.cardType, a.reserved, a.foil, a.skip, a.limit, a.is, a.isNot, a.legal, false))
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("with history", func(t *testing.T) {
		c2ResetFlags(t)
		got := Cards("", "", "", "", "", "", false, false, 0, 0, "", "", "", true)
		if len(got) != 3 || len(got[0].PriceHistory) == 0 {
			t.Errorf("expected price history to be loaded: %+v", got)
		}
	})
}

func TestShowCardOwned(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "17")
	c.Name = "Llanowar Elves"
	c.ScryfallURI = "https://scryfall.com/card/usg/17?utm_source=api"
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 2)
	c2Own(t, client, c, FinishEtched, "en", "nm", 1)

	var err error
	out, _ := captureOutput(t, func() { err = showCard("usg/17") })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Llanowar Elves (usg/17)",
		"Status: In Inventory",
		"Scryfall: https://scryfall.com/card/usg/17\n",
		"* Normal: 2x $1.00 (2.00)",
		"* Foil: 0x $2.00 (0.00)",
		"* Etched: 1x $3.00 (3.00)",
		"Value History (nonfoil, en, nm)",
		"Value History (etched, en, nm)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestShowCardNotOwnedFallsBackToCache(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "17")
	c.Nonfoil = true
	c.Foil = true
	client.getCardsCollection().UpsertCard(&c)

	var err error
	out, _ := captureOutput(t, func() { err = showCard("usg/17") })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Status: Not in Inventory", "Value History (Nonfoil)", "Value History (Foil)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Etched") {
		t.Errorf("etched line shown for unowned card:\n%s", out)
	}
}

func TestShowCardUnknown(t *testing.T) {
	testDB(t)
	var err error
	_, stderr := captureOutput(t, func() { err = showCard("usg/999") })
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(stderr, "Card usg/999 not found") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestShowCardInvalidID(t *testing.T) {
	testDB(t)
	var err error
	captureOutput(t, func() { err = showCard("usg") })
	if err == nil {
		t.Error("expected error for invalid card id")
	}
}

// --min-count counts copies of every finish, including etched.
func TestCardsMinCountIncludesEtched(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c2Own(t, client, testCard("cmr", "1"), FinishEtched, "en", "nm", 2)

	count = 2
	got := c2Names(Cards("", "", "", "", "", "", false, false, 0, 0, "", "", "", false))
	if len(got) != 1 {
		t.Errorf("Cards() with --min-count 2 and 2 etched copies = %v, want the card", got)
	}
}
