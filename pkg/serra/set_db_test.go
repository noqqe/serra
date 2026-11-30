package serra

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func c2SeedSet(t *testing.T, client StorageClient, s Set) {
	t.Helper()
	if err := client.getSetsCollection().UpsertSet(&s); err != nil {
		t.Fatalf("UpsertSet: %v", err)
	}
}

func TestSets(t *testing.T) {
	client := testDB(t)
	old := testCard("lea", "1")
	old.SetName, old.ReleasedAt, old.SetType = "Alpha", "1993-08-05", "core"
	old.Prices.Usd = 100
	newer := testCard("usg", "1")
	newer.SetName, newer.ReleasedAt, newer.SetType = "Urza's Saga", "1998-10-12", "expansion"
	newer2 := testCard("usg", "2")
	newer2.SetName, newer2.ReleasedAt, newer2.SetType = "Urza's Saga", "1998-10-12", "expansion"

	c2Own(t, client, old, FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, newer, FinishNonfoil, "en", "nm", 2)
	c2Own(t, client, newer2, FinishFoil, "en", "nm", 1)

	all := Sets("release", "all")
	if len(all) != 2 || all[0].Code != "lea" || all[1].Code != "usg" {
		t.Fatalf("Sets(release, all) = %+v", all)
	}
	if all[1].Count != 3 || all[1].Unique != 2 || all[1].Value != 2*1+1*2 {
		t.Errorf("usg aggregate = %+v", all[1])
	}

	byValue := Sets("value", "all")
	if byValue[0].Code != "usg" {
		t.Errorf("Sets(value) not sorted ascending by value: %+v", byValue)
	}

	core := Sets("release", "core")
	if len(core) != 1 || core[0].Code != "lea" {
		t.Errorf("Sets(type=core) = %+v", core)
	}
}

func TestShowSetList(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "1")
	c.SetName, c.ReleasedAt = "Urza's Saga", "1998-10-12"
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 2)
	c2SeedSet(t, client, Set{ID: "set-usg", Code: "usg", Name: "Urza's Saga", CardCount: 350})

	out, _ := captureOutput(t, func() { showSetList(Sets("release", "all")) })
	for _, want := range []string{"* 1998 Urza's Saga (usg)", "Cards: 1/350 Total: 2", "Value: $2.00"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestShowSet(t *testing.T) {
	client := testDB(t)
	cheap := testCard("usg", "1")
	cheap.Name, cheap.Rarity = "Cheap", "common"
	pricey := testCard("usg", "2")
	pricey.Name, pricey.Rarity = "Pricey", "mythic"
	pricey.Prices.Usd = 50
	c2Own(t, client, cheap, FinishNonfoil, "en", "nm", 3)
	c2Own(t, client, cheap, FinishEtched, "en", "nm", 1)
	c2Own(t, client, pricey, FinishFoil, "en", "nm", 1)
	c2SeedSet(t, client, Set{
		ID: "set-usg", Code: "usg", Name: "Urza's Saga", SetType: "expansion", ReleasedAt: "1998-10-12", CardCount: 350,
		PriceList: []PriceEntry{{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 4, UsdFoil: 2}},
	})

	var err error
	out, _ := captureOutput(t, func() { err = ShowSet("usg") })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Urza's Saga\n",
		"Type: expansion",
		"Released: 1998-10-12",
		"Set Cards: 2/350",
		"Total Cards: 5",
		"Foil Cards: 1",
		"Total: 5x $8.00", // 3*1 + 1*3 etched + 1*2 foil
		"Normal: 3x $3.00",
		"Foil: 1x $2.00",
		"Etched: 1x $3.00",
		"Mythics: 1",
		"Commons: 4", // copies, not unique cards
		"$6.00",      // price history total (usd + usdfoil)
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Most valuable first.
	if strings.Index(out, "* Pricey") > strings.Index(out, "* Cheap") {
		t.Errorf("most valuable cards not sorted by value:\n%s", out)
	}
}

func TestShowSetNotOwned(t *testing.T) {
	testDB(t)
	_, stderr := captureOutput(t, func() { ShowSet("zzz") })
	if !strings.Contains(stderr, "Set zzz not found or not in your collection") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestShowSetOwnedButSetNotCached(t *testing.T) {
	client := testDB(t)
	c2Own(t, client, testCard("usg", "1"), FinishNonfoil, "en", "nm", 1)
	var err error
	_, stderr := captureOutput(t, func() { err = ShowSet("usg") })
	if err == nil || !strings.Contains(stderr, "Set usg not found") {
		t.Errorf("err = %v, stderr = %q", err, stderr)
	}
}
