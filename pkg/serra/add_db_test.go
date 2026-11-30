package serra

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chzyer/readline"
)

// c2ScryfallCard is a minimal Scryfall /cards/{set}/{number} response.
func c2ScryfallCard(set, number string) string {
	return fmt.Sprintf(`{"object":"card","id":"sf-%[1]s-%[2]s","name":"Scry %[1]s/%[2]s","set":%[1]q,"set_name":"Set %[1]s",`+
		`"collector_number":%[2]q,"rarity":"rare","prices":{"usd":"1.50","usd_foil":"4.00","usd_etched":null,"eur":"1.20","eur_foil":null,"tix":null}}`, set, number)
}

// c2FakeCards serves Scryfall card lookups for the given known cards
// ("set/number") and 404s everything else. It returns a hit counter.
func c2FakeCards(t *testing.T, known ...string) *atomic.Int64 {
	t.Helper()
	var hits atomic.Int64
	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		for _, k := range known {
			if r.URL.Path == "/cards/"+k {
				parts := strings.SplitN(k, "/", 2)
				io.WriteString(w, c2ScryfallCard(parts[0], parts[1]))
				return
			}
		}
		http.NotFound(w, r)
	}))
	return &hits
}

func c2Entry(t *testing.T, client StorageClient, id string) *InventoryEntry {
	t.Helper()
	e, err := client.getInventoryCollection().FindInventoryEntry(id)
	if err != nil {
		t.Fatalf("inventory entry %s: %v", id, err)
	}
	return e
}

func TestAddCardFetchesUncachedCard(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	hits := c2FakeCards(t, "usg/17")

	var err error
	out, _ := captureOutput(t, func() { err = addCard(client, "usg/17", false, 2) })
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Errorf("scryfall hits = %d, want 1", hits.Load())
	}
	want := "✓ Added 2× Scry usg/17 (usg/17, rare, $1.50) · now 2 in collection"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}

	cached, err := client.getCardsCollection().FindCardByID("sf-usg-17")
	if err != nil || cached.Name != "Scry usg/17" {
		t.Fatalf("card not cached: %v %+v", err, cached)
	}
	e := c2Entry(t, client, inventoryID("sf-usg-17", FinishNonfoil, "en", "nm"))
	if e.Count != 2 || e.Set != "usg" || e.CollectorNumber != "17" {
		t.Errorf("entry = %+v", e)
	}
	if len(e.ValueHistory) != 1 || e.ValueHistory[0].Usd != 1.5 || e.ValueHistory[0].UsdFoil != 0 {
		t.Errorf("initial snapshot should hold only the nonfoil price: %+v", e.ValueHistory)
	}

	// Second add uses the cache and increments.
	out, _ = captureOutput(t, func() { err = addCard(client, "usg/17", false, 1) })
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Errorf("cached card was fetched again (hits = %d)", hits.Load())
	}
	if !strings.Contains(out, "now 3 in collection") {
		t.Errorf("output = %q", out)
	}
}

func TestAddCardUnique(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c2FakeCards(t, "usg/17")

	captureOutput(t, func() { addCard(client, "usg/17", true, 1) })
	var err error
	_, stderr := captureOutput(t, func() { err = addCard(client, "usg/17", true, 1) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "! Skipped Scry usg/17 (usg/17, rare, $1.50) · already in collection") {
		t.Errorf("stderr = %q", stderr)
	}
	if e := c2Entry(t, client, inventoryID("sf-usg-17", FinishNonfoil, "en", "nm")); e.Count != 1 {
		t.Errorf("count = %d, want 1 (unique add must not increment)", e.Count)
	}

	// --unique only looks at the exact variant: a foil is still added.
	foil = true
	captureOutput(t, func() { addCard(client, "usg/17", true, 1) })
	if e := c2Entry(t, client, inventoryID("sf-usg-17", FinishFoil, "en", "nm")); e.Count != 1 {
		t.Errorf("foil count = %d, want 1", e.Count)
	}
}

func TestAddCardVariants(t *testing.T) {
	tests := []struct {
		name                    string
		foil, etched            bool
		lang, cond              string
		wantFinish, wantInLabel string
	}{
		{"foil", true, false, "en", "nm", FinishFoil, "(usg/17, rare, $4.00, foil)"},
		{"etched", false, true, "en", "nm", FinishEtched, "(usg/17, rare, $0.00, etched)"},
		{"etched wins over foil", true, true, "en", "nm", FinishEtched, "etched)"},
		{"language and condition", false, false, "de", "lp", FinishNonfoil, "(usg/17, rare, $1.50, de, lp)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := testDB(t)
			c2ResetFlags(t)
			c2FakeCards(t, "usg/17")
			foil, etched, language, condition = tt.foil, tt.etched, tt.lang, tt.cond

			out, _ := captureOutput(t, func() { addCard(client, "usg/17", false, 1) })
			if !strings.Contains(out, tt.wantInLabel) {
				t.Errorf("output %q missing %q", out, tt.wantInLabel)
			}
			e := c2Entry(t, client, inventoryID("sf-usg-17", tt.wantFinish, tt.lang, tt.cond))
			if e.Finish != tt.wantFinish || e.Language != tt.lang || e.Condition != tt.cond || e.Count != 1 {
				t.Errorf("entry = %+v", e)
			}
		})
	}
}

func TestAddCardUnknownCard(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c2FakeCards(t)

	var err error
	_, stderr := captureOutput(t, func() { err = addCard(client, "usg/999", false, 1) })
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(stderr, "✗ Cannot add usg/999 · Card usg/999 not found") {
		t.Errorf("stderr = %q", stderr)
	}
	if n, _ := client.getInventoryCollection().EstimatedDocumentCount(t.Context()); n != 0 {
		t.Errorf("inventory has %d entries, want 0", n)
	}
}

func TestAddCardInvalidID(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	hits := c2FakeCards(t)
	var err error
	captureOutput(t, func() { err = addCard(client, "usg", false, 1) })
	if err == nil {
		t.Error("expected error for invalid card id")
	}
	if hits.Load() != 0 {
		t.Error("invalid id should not reach scryfall")
	}
}

// c2Stdin feeds input to readline for the duration of the test.
func c2Stdin(t *testing.T, input string) {
	t.Helper()
	origIn, origOut := readline.Stdin, readline.Stdout
	readline.Stdin = io.NopCloser(strings.NewReader(input))
	readline.Stdout = c2DiscardCloser{}
	t.Cleanup(func() { readline.Stdin, readline.Stdout = origIn, origOut })
}

func TestAddCardsInteractive(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c2FakeCards(t, "usg/1", "usg/2", "usg/3", "usg/17", "usg/18", "usg/19")
	c2Stdin(t, "17\n18 f\n19 3\n1-3\n")

	captureOutput(t, func() { addCardsInteractive(client, false, "usg") })

	want := map[string]int64{
		inventoryID("sf-usg-17", FinishNonfoil, "en", "nm"): 1,
		inventoryID("sf-usg-18", FinishFoil, "en", "nm"):    1,
		inventoryID("sf-usg-19", FinishNonfoil, "en", "nm"): 3,
		inventoryID("sf-usg-1", FinishNonfoil, "en", "nm"):  1,
		inventoryID("sf-usg-2", FinishNonfoil, "en", "nm"):  1,
		inventoryID("sf-usg-3", FinishNonfoil, "en", "nm"):  1,
	}
	for id, n := range want {
		if e := c2Entry(t, client, id); e.Count != n {
			t.Errorf("%s count = %d, want %d", id, e.Count, n)
		}
	}
}

func TestAddCardsInteractiveNeedsSet(t *testing.T) {
	client := testDB(t)
	stderr := expectFatal(t, func() { addCardsInteractive(client, false, "") })
	if !strings.Contains(stderr, "Interactive mode needs a set") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestAddCardsPickerNothingToPick(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	err := addCardsPicker(client, false, "", 1)
	if err == nil || !strings.Contains(err.Error(), "no cards found to pick from") {
		t.Errorf("err = %v", err)
	}
}

type c2DiscardCloser struct{}

func (c2DiscardCloser) Write(p []byte) (int, error) { return len(p), nil }
func (c2DiscardCloser) Close() error                { return nil }
