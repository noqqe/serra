package serra

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportRowsToDB(t *testing.T) {
	client := testDB(t)
	cards := client.getCardsCollection()

	c1 := testCard("m21", "1")
	c1.ID = "scry-1"
	c2 := testCard("m21", "2")
	c2.ID = "scry-2"
	for _, c := range []*Card{&c1, &c2} {
		if err := cards.UpsertCard(c); err != nil {
			t.Fatalf("upsert card: %v", err)
		}
	}

	rows := []importRow{
		{Line: 2, Name: "First", Set: "m21", CollectorNumber: "1", ScryfallID: "scry-1", Count: 3, Finish: FinishNonfoil, Language: "es", Condition: "lp"},
		{Line: 3, Name: "Second", Set: "m21", CollectorNumber: "2", ScryfallID: "scry-2", Count: 1, Finish: FinishFoil, Language: "en", Condition: "nm"},
		{Line: 4, Name: "First again", Set: "m21", CollectorNumber: "1", ScryfallID: "scry-1", Count: 2, Finish: FinishNonfoil, Language: "es", Condition: "lp"},
	}
	res, failures := importRowsToDB(client, rows, false)
	if len(failures) != 0 {
		t.Fatalf("failures: %v", failures)
	}
	if res.ImportedRows != 3 || res.ImportedCopies != 6 || res.Failed != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}

	inv := client.getInventoryCollection()
	e1, err := inv.FindInventoryEntry(inventoryID("scry-1", FinishNonfoil, "es", "lp"))
	if err != nil || e1.Count != 5 || e1.Set != "m21" || e1.CollectorNumber != "1" {
		t.Fatalf("entry 1 = %+v, %v", e1, err)
	}
	if e1.ValueHistory[0].Usd != 1 {
		t.Errorf("nonfoil snapshot price = %v, want 1", e1.ValueHistory[0].Usd)
	}
	e2, err := inv.FindInventoryEntry(inventoryID("scry-2", FinishFoil, "en", "nm"))
	if err != nil || e2.Count != 1 || e2.ValueHistory[0].Usd != 2 {
		t.Fatalf("entry 2 = %+v, %v", e2, err)
	}

	// --unique skips every variant already present instead of incrementing.
	res, failures = importRowsToDB(client, rows, true)
	if len(failures) != 0 || res.Skipped != 3 || res.ImportedRows != 0 {
		t.Fatalf("unique result = %+v, failures %v", res, failures)
	}
	e1, _ = inv.FindInventoryEntry(inventoryID("scry-1", FinishNonfoil, "es", "lp"))
	if e1.Count != 5 {
		t.Errorf("unique modified count: %d", e1.Count)
	}
}

func TestImportRowsBySetNumberAndFetchedID(t *testing.T) {
	client := testDB(t)
	cards := client.getCardsCollection()
	c := testCard("usg", "17")
	if err := cards.UpsertCard(&c); err != nil {
		t.Fatalf("upsert card: %v", err)
	}

	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cards/fetched-id" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "fetched-id", "name": "Fetched Card", "set": "m21", "collector_number": "99",
			"prices": map[string]string{"usd": "1.50", "usd_foil": "2.50"},
		})
	}))

	rows := []importRow{
		{Line: 2, Name: "By set/number", Set: "usg", CollectorNumber: "17", Count: 1, Finish: FinishNonfoil, Language: "en", Condition: "nm"},
		{Line: 3, Name: "By fetched ID", ScryfallID: "fetched-id", Count: 1, Finish: FinishFoil, Language: "en", Condition: "nm"},
	}
	res, failures := importRowsToDB(client, rows, false)
	if len(failures) != 0 || res.ImportedRows != 2 {
		t.Fatalf("result = %+v, failures = %v", res, failures)
	}
	if _, err := cards.FindCardByCollectorNumber("usg", "17"); err != nil {
		t.Errorf("set/number lookup failed: %v", err)
	}
	fetched, err := cards.FindCardByID("fetched-id")
	if err != nil || fetched.Name != "Fetched Card" {
		t.Errorf("fetched card not cached: %+v, %v", fetched, err)
	}
	entry, err := client.getInventoryCollection().FindInventoryEntry(inventoryID("fetched-id", FinishFoil, "en", "nm"))
	if err != nil || entry.Count != 1 || entry.ValueHistory[0].Usd != 2.5 {
		t.Errorf("fetched entry = %+v, %v", entry, err)
	}
}

func TestImportCommandDryRunAndUnknownSource(t *testing.T) {
	f := filepath.Join(t.TempDir(), "deckbox.csv")
	if err := os.WriteFile(f, []byte(deckboxFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	origDryRun := importDryRun
	importDryRun = true
	t.Cleanup(func() { importDryRun = origDryRun })

	out, _ := captureOutput(t, func() {
		if err := importCmd.RunE(importCmd, []string{"deckbox", f}); err != nil {
			t.Errorf("dry run failed: %v", err)
		}
	})
	if !strings.Contains(out, "Dry run: parsed 3 rows (6 copies)") {
		t.Errorf("unexpected dry-run output: %q", out)
	}
	if err := importCmd.RunE(importCmd, []string{"unknown", f}); err == nil || !strings.Contains(err.Error(), "unknown import source") {
		t.Errorf("expected unknown source error, got %v", err)
	}
	if err := importCmd.RunE(importCmd, []string{"deckbox", filepath.Join(t.TempDir(), "missing.csv")}); err == nil || !strings.Contains(err.Error(), "cannot open") {
		t.Errorf("expected open error, got %v", err)
	}
}
