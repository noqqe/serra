package serra

import (
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func c1Set(id, code, name string) Set {
	return Set{
		ID: id, Code: code, Name: name, CardCount: 100, ReleasedAt: "1998-10-12",
		Created:   bson.NewDateTimeFromTime(fixedTime),
		Updated:   bson.NewDateTimeFromTime(fixedTime),
		PriceList: []PriceEntry{{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 10}},
	}
}

func TestUpsertSetInsertsAndReplaces(t *testing.T) {
	client := testDB(t)
	coll := client.getSetsCollection()

	set := c1Set("s1", "usg", "Urza's Saga")
	if err := coll.UpsertSet(&set); err != nil {
		t.Fatal(err)
	}
	got, err := coll.FindSetByCode("usg")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "s1" || got.Name != "Urza's Saga" || got.CardCount != 100 || len(got.PriceList) != 1 || got.Created != set.Created {
		t.Errorf("stored set = %+v", got)
	}

	// Upsert replaces the whole document.
	set.Name = "Renamed"
	set.PriceList = append(set.PriceList, PriceEntry{Usd: 20})
	if err := coll.UpsertSet(&set); err != nil {
		t.Fatal(err)
	}
	all, err := coll.FindSet(bson.D{}, bson.D{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("got %d sets, want 1 (replaced, not duplicated)", len(all))
	}
	if all[0].Name != "Renamed" || len(all[0].PriceList) != 2 {
		t.Errorf("replaced set = %+v", all[0])
	}
}

func TestFindSetFilterAndSort(t *testing.T) {
	client := testDB(t)
	coll := client.getSetsCollection()
	for _, s := range []Set{c1Set("b", "mmq", "Mercadian Masques"), c1Set("a", "usg", "Urza's Saga"), c1Set("c", "vow", "Crimson Vow")} {
		if err := coll.UpsertSet(&s); err != nil {
			t.Fatal(err)
		}
	}

	got, err := coll.FindSet(bson.D{}, bson.D{{"code", -1}})
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, s := range got {
		codes = append(codes, s.Code)
	}
	if strings.Join(codes, ",") != "vow,usg,mmq" {
		t.Errorf("codes = %v, want vow,usg,mmq", codes)
	}

	got, err = coll.FindSet(bson.D{{"code", "mmq"}}, bson.D{})
	if err != nil || len(got) != 1 || got[0].ID != "b" {
		t.Errorf("filtered = %+v, %v", got, err)
	}
}

func TestFindSetFatalOnQueryError(t *testing.T) {
	client := testDB(t)
	coll := client.getSetsCollection()

	stderr := expectFatal(t, func() {
		coll.FindSet(bson.D{{"$bogus", 1}}, bson.D{})
	})
	if !strings.Contains(stderr, "Could not query set data") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestFindSetByCodeNotFound(t *testing.T) {
	client := testDB(t)
	got, err := client.getSetsCollection().FindSetByCode("nope")
	if err == nil || err.Error() != "Set not found" {
		t.Errorf("err = %v, want Set not found", err)
	}
	if got == nil {
		t.Error("got nil, want empty set")
	}
}

func TestUpdateSet(t *testing.T) {
	client := testDB(t)
	coll := client.getSetsCollection()
	set := c1Set("s1", "usg", "Urza's Saga")
	if err := coll.UpsertSet(&set); err != nil {
		t.Fatal(err)
	}

	err := coll.UpdateSet(bson.M{"_id": "s1"}, bson.M{"$push": bson.M{"serra_prices": PriceEntry{Usd: 42}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := coll.FindSetByCode("usg")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PriceList) != 2 || got.PriceList[1].Usd != 42 {
		t.Errorf("price list = %+v, want appended 42", got.PriceList)
	}

	// Updating an unknown set is a no-op, not an error.
	if err := coll.UpdateSet(bson.M{"_id": "nope"}, bson.M{"$set": bson.M{"name": "x"}}); err != nil {
		t.Errorf("unknown set = %v, want nil", err)
	}
}

func TestUpdateSetFatalOnInvalidUpdate(t *testing.T) {
	client := testDB(t)
	coll := client.getSetsCollection()

	stderr := expectFatal(t, func() {
		coll.UpdateSet(bson.M{"_id": "s1"}, bson.M{"$bogus": bson.M{"x": 1}})
	})
	if !strings.Contains(stderr, "Could not update data") {
		t.Errorf("stderr = %q", stderr)
	}
}
