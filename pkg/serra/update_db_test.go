package serra

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// c2FakeBulk serves a Scryfall /bulk-data index pointing at a gzipped JSONL
// file with the given card lines, both from the same test server.
func c2FakeBulk(t *testing.T, lines ...string) {
	t.Helper()
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	io.WriteString(w, strings.Join(lines, "\n")+"\n")
	w.Close()

	var base string
	srv := fakeScryfall(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bulk-data":
			fmt.Fprintf(rw, `{"object":"list","has_more":false,"data":[`+
				`{"type":"oracle_cards","jsonl_download_uri":"%[1]s/wrong.jsonl.gz"},`+
				`{"type":"default_cards","jsonl_download_uri":"%[1]s/default.jsonl.gz"}]}`, base)
		case "/default.jsonl.gz":
			rw.Write(gz.Bytes())
		default:
			http.NotFound(rw, r)
		}
	}))
	base = srv.URL
}

func TestFetchUpdatedCards(t *testing.T) {
	testDB(t)
	c2FakeBulk(t, c2ScryfallCard("usg", "1"), "", c2ScryfallCard("usg", "2"))

	var cards []Card
	var err error
	out, _ := captureOutput(t, func() { cards, err = fetchUpdatedCards() })
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 || cards[0].ID != "sf-usg-1" || cards[1].Prices.Usd != 1.5 {
		t.Errorf("cards = %+v", cards)
	}
	if !strings.Contains(out, "default.jsonl.gz") || !strings.Contains(out, "Loaded 2 cards") {
		t.Errorf("output = %q", out)
	}
}

func TestImportBulkCards(t *testing.T) {
	client := testDB(t)
	a, b := testCard("usg", "1"), testCard("usg", "2")

	captureOutput(t, func() {
		if err := importBulkCards(client, []Card{a, b}); err != nil {
			t.Fatal(err)
		}
	})
	a.Prices.Usd = 7
	captureOutput(t, func() { importBulkCards(client, []Card{a}) })

	got, err := client.getCardsCollection().FindCardByID(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Prices.Usd != 7 || len(got.PriceHistory) != 2 || got.PriceHistory[1].Usd != 7 {
		t.Errorf("card a = prices %+v history %+v", got.Prices, got.PriceHistory)
	}
	if _, err := client.getCardsCollection().FindCardByID(b.ID); err != nil {
		t.Errorf("unowned card b not imported: %v", err)
	}
}

func TestUpdateFlowCardsOfSet(t *testing.T) {
	client := testDB(t)
	a := testCard("usg", "1")
	c2Own(t, client, a, FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, a, FinishFoil, "en", "nm", 1)
	gone := testCard("usg", "2")
	c2Own(t, client, gone, FinishNonfoil, "en", "nm", 1)
	other := testCard("mmq", "1")
	c2Own(t, client, other, FinishNonfoil, "en", "nm", 1)

	fresh := a
	fresh.Prices = PriceEntry{Usd: 9, UsdFoil: 19, Eur: 8}
	index := newBulkCardIndex([]Card{fresh})
	set := &Set{Code: "usg", Name: "Urza's Saga", ReleasedAt: "1998-10-12"}

	var err error
	_, stderr := captureOutput(t, func() { err = updateCardsOfSet(client, "usg", set, index) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "Card usg/2 not found in bulk data") {
		t.Errorf("missing bulk card should be reported, stderr = %q", stderr)
	}

	nonfoil := c2Entry(t, client, inventoryID(a.ID, FinishNonfoil, "en", "nm"))
	if len(nonfoil.ValueHistory) != 2 || nonfoil.ValueHistory[1].Usd != 9 || nonfoil.ValueHistory[1].UsdFoil != 0 {
		t.Errorf("nonfoil history = %+v", nonfoil.ValueHistory)
	}
	foilEntry := c2Entry(t, client, inventoryID(a.ID, FinishFoil, "en", "nm"))
	if len(foilEntry.ValueHistory) != 2 || foilEntry.ValueHistory[1].Usd != 19 {
		t.Errorf("foil history should carry the foil price in Usd: %+v", foilEntry.ValueHistory)
	}
	if e := c2Entry(t, client, inventoryID(gone.ID, FinishNonfoil, "en", "nm")); len(e.ValueHistory) != 1 {
		t.Errorf("card missing from bulk data got a snapshot: %+v", e.ValueHistory)
	}
	if e := c2Entry(t, client, inventoryID(other.ID, FinishNonfoil, "en", "nm")); len(e.ValueHistory) != 1 {
		t.Errorf("other set was touched: %+v", e.ValueHistory)
	}
}

func TestUpdateFlowCardsOfSetMigratesRekeyedCard(t *testing.T) {
	client := testDB(t)
	old := testCard("usg", "1")
	e := c2Own(t, client, old, FinishFoil, "de", "lp", 3)

	rekeyed := old
	rekeyed.ID = "new-scryfall-id"
	rekeyed.Prices.UsdFoil = 42
	set := &Set{Code: "usg", Name: "Urza's Saga", ReleasedAt: "1998-10-12"}

	captureOutput(t, func() {
		if err := updateCardsOfSet(client, "usg", set, newBulkCardIndex([]Card{rekeyed})); err != nil {
			t.Fatal(err)
		}
	})

	inv := client.getInventoryCollection()
	if _, err := inv.FindInventoryEntry(e.ID); err == nil {
		t.Error("old inventory entry should be gone")
	}
	moved := c2Entry(t, client, inventoryID("new-scryfall-id", FinishFoil, "de", "lp"))
	if moved.CardID != "new-scryfall-id" || moved.Count != 3 || moved.Finish != FinishFoil || moved.Language != "de" || moved.Condition != "lp" {
		t.Errorf("migrated entry = %+v", moved)
	}
	if len(moved.ValueHistory) != 2 || moved.ValueHistory[1].Usd != 42 {
		t.Errorf("history not carried over and extended: %+v", moved.ValueHistory)
	}
}

func TestUpdateFlowCardsOfSetNoEntries(t *testing.T) {
	client := testDB(t)
	if err := updateCardsOfSet(client, "usg", &Set{Code: "usg", ReleasedAt: "1998"}, bulkCardIndex{}); err == nil {
		t.Error("expected error for a set without owned cards")
	}
}

func TestUpdateFlowSet(t *testing.T) {
	client := testDB(t)
	a := testCard("usg", "1")
	a.Prices = PriceEntry{Usd: 2, UsdFoil: 5, UsdEtched: 7, Eur: 1, EurFoil: 4}
	c2Own(t, client, a, FinishNonfoil, "en", "nm", 3)
	c2Own(t, client, a, FinishFoil, "en", "nm", 2)
	c2Own(t, client, a, FinishEtched, "en", "nm", 1)

	created := bson.NewDateTimeFromTime(fixedTime)
	c2SeedSet(t, client, Set{ID: "set-usg", Code: "usg", Name: "Old Name", Created: created,
		PriceList: []PriceEntry{{Usd: 1}}})

	updated := &Set{ID: "set-usg", Code: "usg", Name: "Urza's Saga", CardCount: 350}
	before := time.Now().Add(-time.Second)
	if err := updateSet(client, "usg", updated); err != nil {
		t.Fatal(err)
	}

	got, err := client.getSetsCollection().FindSetByCode("usg")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Urza's Saga" || got.CardCount != 350 {
		t.Errorf("set data not refreshed: %+v", got)
	}
	if got.Created != created || got.Updated.Time().Before(before) {
		t.Errorf("timestamps: created %v updated %v", got.Created.Time(), got.Updated.Time())
	}
	if len(got.PriceList) != 2 {
		t.Fatalf("price list = %+v", got.PriceList)
	}
	p := got.PriceList[1]
	// usd 3*2, usdfoil 2*5 + etched folded in 1*7, eur 3*1, eurfoil 2*4
	if p.Usd != 6 || p.UsdFoil != 17 || p.Eur != 3 || p.EurFoil != 8 {
		t.Errorf("new price entry = %+v", p)
	}
}

func TestUpdateFlowSetNewSet(t *testing.T) {
	client := testDB(t)
	c2Own(t, client, testCard("usg", "1"), FinishNonfoil, "en", "nm", 1)
	if err := updateSet(client, "usg", &Set{ID: "set-usg", Code: "usg"}); err != nil {
		t.Fatal(err)
	}
	got, err := client.getSetsCollection().FindSetByCode("usg")
	if err != nil || len(got.PriceList) != 1 || got.PriceList[0].Usd != 1 {
		t.Errorf("err %v, set %+v", err, got)
	}
}

func TestUpdateFlowSetErrors(t *testing.T) {
	client := testDB(t)
	if err := updateSet(client, "usg", &Set{Code: "mmq"}); err == nil {
		t.Error("expected error for set code mismatch")
	}
	if err := updateSet(client, "usg", &Set{Code: "usg"}); err == nil {
		t.Error("expected error for a set without owned cards")
	}
}

// GetSetByCode returns nil for a code missing from Scryfall's set list
// (e.g. a typo in `serra update <code>`); neither step may dereference it.
func TestUpdateFlowSetUnknownSetCode(t *testing.T) {
	client := testDB(t)
	// Own a card in that set, so updateCardsOfSet gets past its
	// "nothing owned" early return.
	c2Own(t, client, testCard("zzz", "1"), FinishNonfoil, "en", "nm", 1)

	if err := updateCardsOfSet(client, "zzz", nil, bulkCardIndex{}); err == nil {
		t.Error("updateCardsOfSet with an unknown set returned nil, want an error")
	}
	if err := updateSet(client, "zzz", nil); err == nil {
		t.Error("updateSet with an unknown set returned nil, want an error")
	}
}

func TestUpdateFlowTotal(t *testing.T) {
	client := testDB(t)
	a := testCard("usg", "1")
	a.Prices = PriceEntry{Usd: 2, UsdFoil: 5, UsdEtched: 7, Eur: 1, EurFoil: 4}
	c2Own(t, client, a, FinishNonfoil, "en", "nm", 3)
	c2Own(t, client, a, FinishFoil, "en", "nm", 2)
	c2Own(t, client, a, FinishEtched, "en", "nm", 1)

	out, _ := captureOutput(t, func() {
		if err := updateTotal(client); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "Total collection value is now $23.00") {
		t.Errorf("output = %q", out)
	}

	t.Setenv("SERRA_CURRENCY", "EUR")
	out, _ = captureOutput(t, func() { updateTotal(client) })
	if !strings.Contains(out, "Total collection value is now €11.00") {
		t.Errorf("EUR output = %q", out)
	}

	total, _ := client.getTotalCollection().FindTotal()
	if len(total.Value) != 2 {
		t.Fatalf("total history = %+v", total.Value)
	}
	if p := total.Value[0]; p.Usd != 6 || p.UsdFoil != 17 || p.Eur != 3 || p.EurFoil != 8 {
		t.Errorf("total entry = %+v", p)
	}
}
