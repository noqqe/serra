package serra

import (
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// bStatsCards is a small collection used by several stats tests.
func bStatsCards() []OwnedCard {
	mk := func(number, rarity, typeLine, artist string, cmc float64, colors []string, reserved bool, count, foil, etched int64) OwnedCard {
		c := bOwned("tst", number, count, foil, etched)
		c.Rarity = rarity
		c.TypeLine = typeLine
		c.Artist = artist
		c.Cmc = cmc
		c.ColorIdentity = colors
		c.Reserved = reserved
		return c
	}
	return []OwnedCard{
		mk("1", "mythic", "Legendary Creature — Elf Druid", "Alice", 1, []string{"G"}, true, 1, 0, 0),
		mk("2", "rare", "Artifact Creature — Golem", "Alice", 3, nil, false, 2, 1, 0),
		mk("3", "uncommon", "Instant", "Alice", 1, []string{"U"}, false, 0, 0, 3),
		mk("4", "common", "Creature — Elf Warrior // Sorcery — Adventure", "Bob", 2, []string{"G"}, true, 4, 0, 0),
		mk("5", "common", "Basic Land — Forest", "Bob", 0, []string{"G", "U"}, false, 1, 0, 0),
		mk("6", "special", "Enchantment", "Carol", 5, []string{"W"}, false, 1, 0, 0),
	}
}

func bShow(t *testing.T, fn func()) string {
	t.Helper()
	out, _ := captureOutput(t, fn)
	return out
}

func TestShowReservedListStats(t *testing.T) {
	tests := []struct {
		name  string
		cards []OwnedCard
		want  string
	}{
		{"none", nil, "Reserved List: 0\n"},
		{"counts unique cards, not copies", bStatsCards(), "Reserved List: 2\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bShow(t, func() { showReservedListStats(tt.cards) }); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestShowRarityStats(t *testing.T) {
	// copies across all finishes; "special" is not counted anywhere
	want := "\nRarity\nMythics: 1\nRares: 3\nUncommons: 3\nCommons: 5\n"
	if got := bShow(t, func() { showRarityStats(bStatsCards()) }); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	want = "\nRarity\nMythics: 0\nRares: 0\nUncommons: 0\nCommons: 0\n"
	if got := bShow(t, func() { showRarityStats(nil) }); got != want {
		t.Errorf("empty: got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPrintTypeCounts(t *testing.T) {
	counts := map[string]int64{"Elf": 5, "Golem": 3, "Druid": 5, "Wizard": 1}
	tests := []struct {
		name string
		n    int
		want string
	}{
		// descending count, ties broken alphabetically
		{"all", 0, "\nTitle\nDruid: 5\nElf: 5\nGolem: 3\nWizard: 1\n"},
		{"negative means all", -1, "\nTitle\nDruid: 5\nElf: 5\nGolem: 3\nWizard: 1\n"},
		{"top 2", 2, "\nTitle\nDruid: 5\nElf: 5\n"},
		{"n larger than entries", 10, "\nTitle\nDruid: 5\nElf: 5\nGolem: 3\nWizard: 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bShow(t, func() { printTypeCounts("Title", counts, tt.n) }); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}

	t.Run("empty", func(t *testing.T) {
		if got := bShow(t, func() { printTypeCounts("Title", nil, 0) }); got != "\nTitle\n" {
			t.Errorf("got %q", got)
		}
	})
}

func TestShowTypeStats(t *testing.T) {
	got := bShow(t, func() { showTypeStats(bStatsCards()) })
	// Copies per type. Card 4 is "Creature — Elf Warrior // Sorcery — Adventure" (4 copies).
	want := "\nMain Types\n" +
		"Creature: 8\n" + // 1 + 3 + 4
		"Sorcery: 4\n" +
		"Artifact: 3\n" +
		"Instant: 3\n" +
		"Enchantment: 1\n" +
		"Land: 1\n" +
		"\nSub Types (Top 10)\n" +
		"Elf: 5\n" +
		"Adventure: 4\n" +
		"Warrior: 4\n" +
		"Golem: 3\n" +
		"Druid: 1\n" +
		"Forest: 1\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	t.Run("sub types limited to 10", func(t *testing.T) {
		c := bOwned("tst", "1", 1, 0, 0)
		c.TypeLine = "Creature — A B C D E F G H I J K L"
		got := bShow(t, func() { showTypeStats([]OwnedCard{c}) })
		_, subs, _ := strings.Cut(got, "Sub Types (Top 10)\n")
		if n := strings.Count(subs, "\n"); n != 10 {
			t.Errorf("got %d sub type lines, want 10:\n%s", n, subs)
		}
		if strings.Contains(subs, "K:") || strings.Contains(subs, "L:") {
			t.Errorf("expected alphabetical tie-break to cut K and L:\n%s", subs)
		}
	})
}

func TestShowCardsAddedPerMonth(t *testing.T) {
	at := func(y int, m time.Month) OwnedCard {
		c := bOwned("tst", "1", 1, 0, 0)
		c.Created = bson.NewDateTimeFromTime(time.Date(y, m, 15, 12, 0, 0, 0, time.UTC))
		return c
	}
	cards := []OwnedCard{at(2024, 3), at(2023, 12), at(2024, 3), at(2024, 1), at(2023, 12), at(2024, 3)}
	want := "\nCards added over time\n2023-12: 2\n2024-01: 1\n2024-03: 3\n"
	if got := bShow(t, func() { showCardsAddedPerMonth(cards) }); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if got := bShow(t, func() { showCardsAddedPerMonth(nil) }); got != "\nCards added over time\n" {
		t.Errorf("empty: got %q", got)
	}
}

func TestShowManaCurveStats(t *testing.T) {
	// unique cards per cmc, ascending
	want := "\nMana Curve\n0: 1\n1: 2\n2: 1\n3: 1\n5: 1\n"
	if got := bShow(t, func() { showManaCurveStats(bStatsCards()) }); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := bShow(t, func() { showManaCurveStats(nil) }); got != "\nMana Curve\n" {
		t.Errorf("empty: got %q", got)
	}
}

func TestShowArtistStats(t *testing.T) {
	// unique cards per artist, descending (counts are distinct to keep the
	// order deterministic: the sort is not stable for ties)
	want := "\nArtists (Top 10)\nAlice: 3\nBob: 2\nCarol: 1\n"
	if got := bShow(t, func() { showArtistStats(bStatsCards()) }); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	t.Run("limited to 10", func(t *testing.T) {
		var cards []OwnedCard
		for i := 0; i < 12; i++ {
			c := bOwned("tst", "1", 1, 0, 0)
			c.Artist = string(rune('A' + i))
			cards = append(cards, c)
		}
		got := bShow(t, func() { showArtistStats(cards) })
		if n := strings.Count(got, ": 1\n"); n != 10 {
			t.Errorf("got %d artist lines, want 10:\n%s", n, got)
		}
	})
}

func TestShowColorStats(t *testing.T) {
	// Only mono-colored cards count, by copies. Green: 1 + 4, Blue: 3, White: 1;
	// colorless (card 2) and multicolor (card 5) are skipped.
	got := bShow(t, func() { showColorStats(bStatsCards()) })
	if !strings.HasPrefix(got, "\nColors\nGreen: 5\nBlue: 3\nWhite: 1\n") || strings.Count(got, "\n") != 5 {
		t.Errorf("got:\n%s", got)
	}
	if got := bShow(t, func() { showColorStats(nil) }); got != "\nColors\n" {
		t.Errorf("empty: got %q", got)
	}
}

func TestShowPriceDistributionStats(t *testing.T) {
	mk := func(usd, usdFoil, usdEtched float64, count, foil, etched int64) OwnedCard {
		c := bOwned("tst", "1", count, foil, etched)
		c.Prices = PriceEntry{Usd: usd, UsdFoil: usdFoil, UsdEtched: usdEtched}
		return c
	}
	cards := []OwnedCard{
		mk(150, 0, 0, 1, 2, 0),     // 1 copy >= 100; 2 foil copies without price
		mk(100, 0.5, 0.1, 2, 1, 3), // 2 copies >= 100 (boundary); 1 foil in 0.5-1; 3 etched < 0.2
		mk(0.2, 0, 0, 1, 0, 0),     // boundary of the lowest bucket
		mk(7, 0, 0, 0, 0, 0),       // owns nothing, adds nothing
	}
	got := bShow(t, func() { showPriceDistributionStats(cards) })
	want := "\nPrice Distribution\n" +
		">= $100.00: 3 ($350.00)\n" +
		"$80.00 - $100.00: 0 ($0.00)\n" +
		"$50.00 - $80.00: 0 ($0.00)\n" +
		"$40.00 - $50.00: 0 ($0.00)\n" +
		"$30.00 - $40.00: 0 ($0.00)\n" +
		"$20.00 - $30.00: 0 ($0.00)\n" +
		"$10.00 - $20.00: 0 ($0.00)\n" +
		"$5.00 - $10.00: 0 ($0.00)\n" +
		"$1.00 - $5.00: 0 ($0.00)\n" +
		"$0.50 - $1.00: 1 ($0.50)\n" +
		"$0.20 - $0.50: 1 ($0.20)\n" +
		"< $0.20: 3 ($0.30)\n" +
		"No price: 2\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	t.Run("EUR has no etched price", func(t *testing.T) {
		t.Setenv("SERRA_CURRENCY", "EUR")
		c := bOwned("tst", "1", 0, 0, 2) // etched only
		got := bShow(t, func() { showPriceDistributionStats([]OwnedCard{c}) })
		if !strings.Contains(got, ">= €100.00: 0 (€0.00)\n") || !strings.HasSuffix(got, "No price: 2\n") {
			t.Errorf("got:\n%s", got)
		}
	})
}
