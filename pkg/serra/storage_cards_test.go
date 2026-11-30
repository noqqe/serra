package serra

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestToBsonM(t *testing.T) {
	c := testCard("usg", "17")
	c.PriceHistory = []PriceEntry{{Usd: 9}}
	m, err := toBsonM(&c)
	if err != nil {
		t.Fatal(err)
	}
	// Card has no bson tags apart from _id/price_history, so fields are
	// lowercased Go names.
	if m["_id"] != c.ID || m["collectornumber"] != "17" || m["set"] != "usg" {
		t.Errorf("unexpected keys/values: _id=%v collectornumber=%v set=%v", m["_id"], m["collectornumber"], m["set"])
	}
	if _, ok := m["price_history"]; !ok {
		t.Error("price_history missing")
	}
	if _, ok := m["collector_number"]; ok {
		t.Error("JSON field name leaked into bson")
	}

	p, err := toBsonM(PriceEntry{Date: aDay(0), Usd: 1.5, EurFoil: 2})
	if err != nil {
		t.Fatal(err)
	}
	if p["usd"] != 1.5 || p["eur_foil"] != 2.0 || p["date"] != aDay(0) {
		t.Errorf("price entry = %v", p)
	}

	if _, err := toBsonM(42); err == nil {
		t.Error("expected an error marshalling a non-document")
	}
}

func TestCardUpsertPipeline(t *testing.T) {
	c := testCard("usg", "17")
	c.PriceHistory = []PriceEntry{{Usd: 99}} // must not overwrite the stored history
	snapDate := aDay(5)

	pipeline, err := cardUpsertPipeline(&c, snapDate)
	if err != nil {
		t.Fatal(err)
	}
	if len(pipeline) != 1 {
		t.Fatalf("pipeline has %d stages, want 1", len(pipeline))
	}
	stage := pipeline[0]
	if len(stage) != 1 || stage[0].Key != "$replaceWith" {
		t.Fatalf("stage = %v, want a single $replaceWith", stage)
	}
	merge := stage[0].Value.(bson.D)
	if merge[0].Key != "$mergeObjects" {
		t.Fatalf("expected $mergeObjects, got %v", merge[0].Key)
	}
	parts := merge[0].Value.(bson.A)
	if len(parts) != 3 || parts[0] != "$$ROOT" {
		t.Fatalf("merge parts = %v", parts)
	}

	cardDoc := parts[1].(bson.M)
	if _, ok := cardDoc["price_history"]; ok {
		t.Error("card document must not carry price_history")
	}
	if cardDoc["_id"] != c.ID || cardDoc["name"] != c.Name {
		t.Errorf("card document = _id %v name %v", cardDoc["_id"], cardDoc["name"])
	}

	history := parts[2].(bson.D)
	if history[0].Key != "price_history" {
		t.Fatalf("third part = %v", history)
	}
	concat := history[0].Value.(bson.D)[0]
	if concat.Key != "$concatArrays" {
		t.Fatalf("expected $concatArrays, got %v", concat.Key)
	}
	arrays := concat.Value.(bson.A)
	ifNull := arrays[0].(bson.D)[0]
	if ifNull.Key != "$ifNull" || ifNull.Value.(bson.A)[0] != "$price_history" {
		t.Errorf("existing history should default to [], got %v", ifNull)
	}
	appended := arrays[1].(bson.A)
	if len(appended) != 1 {
		t.Fatalf("appended %d snapshots, want 1", len(appended))
	}
	snap := appended[0].(bson.M)
	if snap["date"] != snapDate || snap["usd"] != c.Prices.Usd || snap["usd_foil"] != c.Prices.UsdFoil {
		t.Errorf("snapshot = %v, want current prices dated %v", snap, snapDate)
	}
	// The card's own price date is not touched.
	if c.Prices.Date == snapDate {
		t.Error("cardUpsertPipeline modified the card's price date")
	}
}
