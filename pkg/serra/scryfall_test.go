package serra

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	fatihcolor "github.com/fatih/color"
)

func TestValueForFinish(t *testing.T) {
	c := testCard("usg", "17") // Usd 1, UsdFoil 2, UsdEtched 3, Eur 0.5, EurFoil 1.5
	tests := []struct {
		cur, finish string
		want        float64
	}{
		{"USD", FinishNonfoil, 1},
		{"USD", FinishFoil, 2},
		{"USD", FinishEtched, 3},
		{"USD", "unknown", 1},
		{"EUR", FinishNonfoil, 0.5},
		{"EUR", FinishFoil, 1.5},
		{"EUR", FinishEtched, 0}, // Scryfall has no EUR etched price
		{"EUR", "", 0.5},
	}
	for _, tt := range tests {
		t.Run(tt.cur+"/"+tt.finish, func(t *testing.T) {
			t.Setenv("SERRA_CURRENCY", tt.cur)
			if got := c.valueForFinish(tt.finish); got != tt.want {
				t.Errorf("valueForFinish(%q) = %v, want %v", tt.finish, got, tt.want)
			}
		})
	}
}

func TestValueGetters(t *testing.T) {
	c := testCard("usg", "17")
	for _, cur := range []string{"USD", "EUR"} {
		t.Run(cur, func(t *testing.T) {
			t.Setenv("SERRA_CURRENCY", cur)
			if got, want := c.getValue(), c.valueForFinish(FinishNonfoil); got != want {
				t.Errorf("getValue() = %v, want %v", got, want)
			}
			if got, want := c.getFoilValue(), c.valueForFinish(FinishFoil); got != want {
				t.Errorf("getFoilValue() = %v, want %v", got, want)
			}
			if got, want := c.getEtchedValue(), c.valueForFinish(FinishEtched); got != want {
				t.Errorf("getEtchedValue() = %v, want %v", got, want)
			}
		})
	}
}

func TestPriceEntryForFinish(t *testing.T) {
	p := PriceEntry{Date: aDay(0), Usd: 1, UsdFoil: 2, UsdEtched: 3, Eur: 4, EurFoil: 5, Tix: 6}
	tests := []struct {
		finish string
		want   PriceEntry
	}{
		{FinishNonfoil, PriceEntry{Date: aDay(0), Usd: 1, Eur: 4}},
		{FinishFoil, PriceEntry{Date: aDay(0), Usd: 2, Eur: 5}},
		{FinishEtched, PriceEntry{Date: aDay(0), Usd: 3}},
		{"other", PriceEntry{Date: aDay(0), Usd: 1, Eur: 4}},
	}
	for _, tt := range tests {
		if got := priceEntryForFinish(p, tt.finish); got != tt.want {
			t.Errorf("priceEntryForFinish(%q) = %+v, want %+v", tt.finish, got, tt.want)
		}
	}
}

func TestPriceHistoryForFinish(t *testing.T) {
	history := []PriceEntry{
		{Date: aDay(0), Usd: 1, UsdFoil: 10, Eur: 2, EurFoil: 20},
		{Date: aDay(1), Usd: 3, UsdFoil: 30, Eur: 4, EurFoil: 40},
	}
	got := priceHistoryForFinish(history, FinishFoil)
	want := []PriceEntry{{Date: aDay(0), Usd: 10, Eur: 20}, {Date: aDay(1), Usd: 30, Eur: 40}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("priceHistoryForFinish() = %+v, want %+v", got, want)
	}
	if got := priceHistoryForFinish(nil, FinishFoil); len(got) != 0 {
		t.Errorf("priceHistoryForFinish(nil) = %+v, want empty", got)
	}
	// The input is left untouched.
	if history[0].UsdFoil != 10 {
		t.Errorf("input history was modified: %+v", history[0])
	}
}

func TestColorizeValue(t *testing.T) {
	// Colors are disabled in tests, so only the formatting is visible.
	tests := map[float64]string{0: "0.00", 0.999: "1.00", 1: "1.00", 1.5: "1.50", 5.01: "5.01", 10: "10.00", 123.456: "123.46"}
	for v, want := range tests {
		if got := colorizeValue(v); got != want {
			t.Errorf("colorizeValue(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestColorizeValueColors(t *testing.T) {
	// With colors on, each price band gets its own color.
	withColors(t)
	tests := []struct {
		v    float64
		want string
	}{
		{0.5, "0.50"},
		{2, Green("%.2f", 2.0)},
		{6, Yellow("%.2f", 6.0)},
		{11, Red("%.2f", 11.0)},
	}
	for _, tt := range tests {
		if got := colorizeValue(tt.v); got != tt.want {
			t.Errorf("colorizeValue(%v) = %q, want %q", tt.v, got, tt.want)
		}
	}
	if Green("x") == Red("x") || Green("x") == "x" {
		t.Fatal("expected distinct colored output with colors enabled")
	}
}

func TestColoredValueGetters(t *testing.T) {
	c := testCard("usg", "17")
	c.Prices.Usd, c.Prices.UsdFoil, c.Prices.UsdEtched = 0.25, 7, 12
	if got := c.getColoredValue(); got != "0.25" {
		t.Errorf("getColoredValue() = %q", got)
	}
	if got := c.getColoredFoilValue(); got != "7.00" {
		t.Errorf("getColoredFoilValue() = %q", got)
	}
	if got := c.getColoredValueForFinish(FinishEtched); got != "12.00" {
		t.Errorf("getColoredValueForFinish(etched) = %q", got)
	}
}

func TestQueryScryfallHeaders(t *testing.T) {
	var got http.Header
	var path string
	srv := fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		path = r.URL.Path
		w.WriteHeader(http.StatusTeapot)
	}))

	resp, err := queryScryfall(srv.URL + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTeapot {
		t.Errorf("status = %d", resp.StatusCode)
	}
	if path != "/ping" {
		t.Errorf("path = %q", path)
	}
	if ua := got.Get("User-Agent"); ua != "Serra/"+Version {
		t.Errorf("User-Agent = %q, want Serra/%s", ua, Version)
	}
	if a := got.Get("Accept"); a != "application/json;q=0.9,*/*;q=0.8" {
		t.Errorf("Accept = %q", a)
	}
	if ct := got.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestFetchCard(t *testing.T) {
	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cards/usg/17" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"id":"abc","name":"Llanowar Elves","set":"usg","collector_number":"17","rarity":"common",
			"prices":{"usd":"0.25","usd_foil":"1.50","eur":"0.20","eur_foil":null}}`)
	}))

	card, err := fetchCard("usg", "17")
	if err != nil {
		t.Fatal(err)
	}
	if card.ID != "abc" || card.Name != "Llanowar Elves" || card.CollectorNumber != "17" || card.Set != "usg" {
		t.Errorf("unexpected card %+v", card)
	}
	if card.Prices.Usd != 0.25 || card.Prices.UsdFoil != 1.5 || card.Prices.Eur != 0.2 || card.Prices.EurFoil != 0 {
		t.Errorf("unexpected prices %+v", card.Prices)
	}

	card, err = fetchCard("usg", "999")
	if err == nil || !strings.Contains(err.Error(), "usg/999 not found") {
		t.Errorf("err = %v, want not found", err)
	}
	if card == nil || card.ID != "" {
		t.Errorf("card = %+v, want empty card", card)
	}
}

func TestFetchCardFatalPaths(t *testing.T) {
	t.Run("invalid json", func(t *testing.T) {
		fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{not json`)
		}))
		expectFatal(t, func() { fetchCard("usg", "17") })
	})
	t.Run("unreachable", func(t *testing.T) {
		aUnreachableScryfall(t)
		expectFatal(t, func() { fetchCard("usg", "17") })
	})
}

func TestFetchSets(t *testing.T) {
	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sets" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[{"code":"usg","name":"Urza's Saga","card_count":350,"id":"s1"},{"code":"mmq","name":"Mercadian Masques"}]}`)
	}))
	sets, err := fetchSets()
	if err != nil {
		t.Fatal(err)
	}
	if len(sets.Data) != 2 || sets.Data[0].Code != "usg" || sets.Data[0].CardCount != 350 || sets.Data[0].ID != "s1" || sets.Data[1].Name != "Mercadian Masques" {
		t.Errorf("unexpected sets %+v", sets.Data)
	}
}

func TestFetchSetsErrors(t *testing.T) {
	t.Run("non-200", func(t *testing.T) {
		fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		sets, err := fetchSets()
		if err == nil {
			t.Fatal("expected an error")
		}
		if sets == nil || len(sets.Data) != 0 {
			t.Errorf("sets = %+v, want empty", sets)
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[`)
		}))
		expectFatal(t, func() { fetchSets() })
	})
	t.Run("unreachable", func(t *testing.T) {
		aUnreachableScryfall(t)
		expectFatal(t, func() { fetchSets() })
	})
}

// aUnreachableScryfall points scryfallAPI at a server that is already shut
// down, so every request fails at the transport level.
func aUnreachableScryfall(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	orig := scryfallAPI
	scryfallAPI = srv.URL
	t.Cleanup(func() { scryfallAPI = orig })
}

// withColors turns colored output on for the duration of the test.
func withColors(t *testing.T) {
	t.Helper()
	orig := fatihcolor.NoColor
	fatihcolor.NoColor = false
	t.Cleanup(func() { fatihcolor.NoColor = orig })
}
