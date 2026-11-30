package serra

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestAddTotalCreatesAndAppends(t *testing.T) {
	client := testDB(t)
	coll := client.getTotalCollection()

	first := PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 10, Eur: 9}
	second := PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime.AddDate(0, 0, 1)), Usd: 12, Eur: 11}
	if err := coll.AddTotal(first); err != nil {
		t.Fatal(err)
	}
	if err := coll.AddTotal(second); err != nil {
		t.Fatal(err)
	}

	total, err := coll.FindTotal()
	if err != nil {
		t.Fatal(err)
	}
	if total.ID != "1" {
		t.Errorf("ID = %q, want 1", total.ID)
	}
	if len(total.Value) != 2 || total.Value[0] != first || total.Value[1] != second {
		t.Errorf("value = %+v, want [first second]", total.Value)
	}

	// Only ever a single total document.
	n, err := coll.CountDocuments(context.TODO(), bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d total documents, want 1", n)
	}
}

func TestFindTotalBeforeFirstUpdate(t *testing.T) {
	client := testDB(t)

	total, err := client.getTotalCollection().FindTotal()
	if err != nil {
		t.Fatalf("FindTotal() on an empty database: %v", err)
	}
	if len(total.Value) != 0 {
		t.Errorf("FindTotal() on an empty database returned history %v, want none", total.Value)
	}
}
