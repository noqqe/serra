package serra

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// aDay returns a price-entry date n days after fixedTime.
func aDay(n int) bson.DateTime {
	return bson.NewDateTimeFromTime(fixedTime.AddDate(0, 0, n))
}

func TestStringToTime(t *testing.T) {
	// Noon UTC stays on the same calendar day in every real time zone.
	got := stringToTime(bson.NewDateTimeFromTime(fixedTime))
	if want := fixedTime.Local().Format("2006-01-02"); got != want {
		t.Errorf("stringToTime() = %q, want %q", got, want)
	}
	if got != "2024-03-15" && time.Local == time.UTC {
		t.Errorf("stringToTime() = %q, want 2024-03-15", got)
	}
}

func TestMissing(t *testing.T) {
	tests := []struct {
		name string
		a, b []string
		want []string
	}{
		{"nothing missing", []string{"1", "2", "3"}, []string{"1", "3"}, []string{}},
		{"some missing", []string{"1", "3"}, []string{"1", "2", "3", "4"}, []string{"2", "4"}},
		{"a empty", nil, []string{"1", "2"}, []string{"1", "2"}},
		{"b empty", []string{"1"}, nil, []string{}},
		{"keeps order of b and duplicates", []string{"1"}, []string{"5", "2", "5"}, []string{"5", "2", "5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := missing(tt.a, tt.b); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("missing(%v, %v) = %#v, want %#v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestParseCardID(t *testing.T) {
	tests := []struct {
		in         string
		set, num   string
		wantErr    bool
		wantStderr bool
	}{
		{in: "usg/17", set: "usg", num: "17"},
		{in: "mh2/261a", set: "mh2", num: "261a"},
		{in: "usg/17/extra", set: "usg", num: "17"},
		{in: "usg", wantErr: true, wantStderr: true},
		{in: "usg/", wantErr: true, wantStderr: true},
		{in: "/17", wantErr: true, wantStderr: true},
		{in: "/", wantErr: true, wantStderr: true},
		{in: "", wantErr: true, wantStderr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var set, num string
			var err error
			_, stderr := captureOutput(t, func() { set, num, err = parseCardID(tt.in) })
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseCardID(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if set != tt.set || num != tt.num {
				t.Errorf("parseCardID(%q) = (%q, %q), want (%q, %q)", tt.in, set, num, tt.set, tt.num)
			}
			if tt.wantStderr && !strings.Contains(stderr, "Invalid card") {
				t.Errorf("stderr = %q, want an 'Invalid card' error line", stderr)
			}
			if !tt.wantStderr && stderr != "" {
				t.Errorf("unexpected stderr %q", stderr)
			}
		})
	}
}

func TestConvertManaSymbols(t *testing.T) {
	tests := []struct {
		in   []any
		want string
	}{
		{nil, "None"},
		{[]any{}, "None"},
		{[]any{"B"}, "Black"},
		{[]any{"R"}, "Red"},
		{[]any{"G"}, "Green"},
		{[]any{"U"}, "Blue"},
		{[]any{"W"}, "White"},
		{[]any{"W", "U", "B", "R", "G"}, "WhiteBlueBlackRedGreen"},
		{[]any{"C", "X"}, ""},
	}
	for _, tt := range tests {
		if got := convertManaSymbols(tt.in); got != tt.want {
			t.Errorf("convertManaSymbols(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestRarityBreakdown(t *testing.T) {
	owned := func(rarity string, n, foil, etched int64) OwnedCard {
		c := OwnedCard{Count: n, CountFoil: foil, CountEtched: etched}
		c.Rarity = rarity
		return c
	}
	got := rarityBreakdown([]OwnedCard{
		owned("rare", 1, 1, 0),
		owned("rare", 2, 0, 1),
		owned("uncommon", 3, 0, 0),
		owned("common", 4, 1, 0),
		owned("mythic", 0, 0, 2),
		owned("special", 9, 9, 9),
	})
	want := Rarities{Rares: 5, Uncommons: 3, Commons: 5, Mythics: 2}
	if got != want {
		t.Errorf("rarityBreakdown() = %+v, want %+v", got, want)
	}
	if got := rarityBreakdown(nil); got != (Rarities{}) {
		t.Errorf("rarityBreakdown(nil) = %+v, want zero", got)
	}
}

func TestLanguageName(t *testing.T) {
	tests := map[string]string{
		"en": "English", "de": "German", "fr": "French", "it": "Italian",
		"es": "Spanish", "pt": "Portuguese", "ja": "Japanese", "ko": "Korean",
		"ru": "Russian", "zhs": "Chinese Simplified", "zht": "Chinese Traditional",
		"ph": "ph", "": "",
	}
	for code, want := range tests {
		if got := languageName(code); got != want {
			t.Errorf("languageName(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestFilterForDigits(t *testing.T) {
	tests := map[string]int{
		"17":    17,
		"261a":  261,
		"★12":   12,
		"a1b2c": 12,
		"abc":   0,
		"":      0,
	}
	for in, want := range tests {
		if got := filterForDigits(in); got != want {
			t.Errorf("filterForDigits(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestShowPriceHistory(t *testing.T) {
	d := func(n int) string { return stringToTime(aDay(n)) }
	history := []PriceEntry{
		{Date: aDay(0), Usd: 1.00, UsdFoil: 10, Eur: 2.00},
		{Date: aDay(1), Usd: 1.10, UsdFoil: 10, Eur: 2.00}, // +10%: shown
		{Date: aDay(2), Usd: 1.12, UsdFoil: 10, Eur: 2.02}, // +1.8%: hidden
		{Date: aDay(3), Usd: 1.08, UsdFoil: 10, Eur: 2.02}, // -3.6%: hidden
		{Date: aDay(4), Usd: 0.54, UsdFoil: 10, Eur: 1.01}, // last: always shown
	}

	t.Run("usd", func(t *testing.T) {
		out, _ := captureOutput(t, func() { showPriceHistory(history, "* ", false) })
		want := "* " + d(0) + " $1.00\n" +
			"* " + d(1) + " $1.10 (+10.00%, +$0.10)\n" +
			"* " + d(4) + " $0.54 (-50.00%, -$0.54)\n"
		if out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("eur", func(t *testing.T) {
		t.Setenv("SERRA_CURRENCY", "EUR")
		out, _ := captureOutput(t, func() { showPriceHistory(history, "", false) })
		// 2.00 -> 2.00 is neither >5% nor last, 2.02 is +1%, last drops 50%.
		want := d(0) + " €2.00\n" +
			d(4) + " €1.01 (-50.00%, -€1.01)\n"
		if out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("total sums nonfoil and foil", func(t *testing.T) {
		out, _ := captureOutput(t, func() {
			showPriceHistory([]PriceEntry{
				{Date: aDay(0), Usd: 1, UsdFoil: 1},
				{Date: aDay(1), Usd: 2, UsdFoil: 2},
			}, "", true)
		})
		want := d(0) + " $2.00\n" + d(1) + " $4.00 (+100.00%, +$2.00)\n"
		if out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("unchanged last entry is shown", func(t *testing.T) {
		out, _ := captureOutput(t, func() {
			showPriceHistory([]PriceEntry{{Date: aDay(0), Usd: 3}, {Date: aDay(1), Usd: 3}}, "", false)
		})
		want := d(0) + " $3.00\n" + d(1) + " $3.00 (+0.00%, +$0.00)\n"
		if out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})

	t.Run("empty", func(t *testing.T) {
		out, _ := captureOutput(t, func() { showPriceHistory(nil, "", false) })
		if out != "" {
			t.Errorf("expected no output, got %q", out)
		}
	})
}
