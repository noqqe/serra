package serra

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestShowValueStats(t *testing.T) {
	client := testDB(t)
	totals := client.getTotalCollection()
	totals.AddTotal(PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 10, UsdFoil: 5})

	c := testCard("usg", "1")
	owned := []OwnedCard{{Card: c, Count: 2, CountFoil: 1, CountEtched: 1}}

	out, _ := captureOutput(t, func() { showValueStats(owned, totals) })
	for _, want := range []string{
		"Total: 4",
		"Unique: 1",
		"Normal: 2",
		"Foil: 1",
		"Etched: 1",
		"Total: $7.00", // 2*1 + 1*2 + 1*3
		"Normal: $2.00",
		"Foils: $2.00",
		"Average Card: $1.75",
		"History:",
		"$15.00",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestShowValueStatsEmptyCollection(t *testing.T) {
	client := testDB(t)
	totals := client.getTotalCollection()
	totals.AddTotal(PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime)})

	out, _ := captureOutput(t, func() { showValueStats(nil, totals) })
	if strings.Contains(out, "Average Card") {
		t.Errorf("average must not be shown (division by zero) for an empty collection:\n%s", out)
	}
	if strings.Contains(out, "Etched:") {
		t.Errorf("etched line shown without etched cards:\n%s", out)
	}
}

func TestStats(t *testing.T) {
	client := testDB(t)
	client.getTotalCollection().AddTotal(PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 3})
	c := testCard("usg", "1")
	c.TypeLine = "Creature — Angel"
	c.Artist = "Douglas Shuler"
	c.ColorIdentity = []string{"W"}
	c.Cmc = 5
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 3)

	out, _ := captureOutput(t, Stats)
	for _, want := range []string{"Cards", "Total: 3", "Total Value", "Price Distribution", "Douglas Shuler"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestStatsBeforeFirstUpdate(t *testing.T) {
	client := testDB(t)
	c2Own(t, client, testCard("usg", "1"), FinishNonfoil, "en", "nm", 1)

	// Must not exit: a never-updated collection simply has no history yet.
	out, _ := captureOutput(t, Stats)
	for _, want := range []string{"Total Value", "History:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
