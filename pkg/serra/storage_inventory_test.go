package serra

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestInventoryID(t *testing.T) {
	if got := inventoryID("abc", FinishFoil, "de", "lp"); got != "abc|foil|de|lp" {
		t.Errorf("inventoryID() = %q", got)
	}
	// Every component takes part in the key.
	base := inventoryID("abc", FinishNonfoil, "en", "nm")
	for _, other := range []string{
		inventoryID("abd", FinishNonfoil, "en", "nm"),
		inventoryID("abc", FinishFoil, "en", "nm"),
		inventoryID("abc", FinishNonfoil, "de", "nm"),
		inventoryID("abc", FinishNonfoil, "en", "lp"),
	} {
		if other == base {
			t.Errorf("inventoryID collision: %q", other)
		}
	}
}

func TestFinishSuffix(t *testing.T) {
	tests := map[string]string{FinishNonfoil: "", FinishFoil: ", foil", FinishEtched: ", etched", "": "", "weird": ""}
	for in, want := range tests {
		if got := finishSuffix(in); got != want {
			t.Errorf("finishSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVariantLabel(t *testing.T) {
	c := testCard("usg", "17")
	c.Name = "Llanowar Elves"
	tests := []struct {
		name                        string
		cur                         string
		finish, language, condition string
		want                        string
	}{
		{"defaults", "USD", FinishNonfoil, "en", "nm", "Llanowar Elves (usg/17, common, $0.25)"},
		{"foil", "USD", FinishFoil, "en", "nm", "Llanowar Elves (usg/17, common, $0.25, foil)"},
		{"everything non-default", "EUR", FinishEtched, "de", "lp", "Llanowar Elves (usg/17, common, €0.25, etched, de, lp)"},
		{"language only", "USD", FinishNonfoil, "ja", "nm", "Llanowar Elves (usg/17, common, $0.25, ja)"},
		{"condition only", "USD", FinishNonfoil, "en", "dmg", "Llanowar Elves (usg/17, common, $0.25, dmg)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SERRA_CURRENCY", tt.cur)
			if got := variantLabel(&c, "0.25", tt.finish, tt.language, tt.condition); got != tt.want {
				t.Errorf("variantLabel() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValueHistoryAppend(t *testing.T) {
	snap := PriceEntry{Date: aDay(0), Usd: 1}
	now := aDay(1)
	m, ok := valueHistoryAppend("abc|foil|en|nm", snap, now).(*mongo.UpdateOneModel)
	if !ok {
		t.Fatalf("valueHistoryAppend returned %T, want *mongo.UpdateOneModel", m)
	}
	if got := m.Filter.(bson.M)["_id"]; got != "abc|foil|en|nm" {
		t.Errorf("filter _id = %v", got)
	}
	update := m.Update.(bson.M)
	if got := update["$push"].(bson.M)["value_history"]; got != snap {
		t.Errorf("$push value_history = %v, want %v", got, snap)
	}
	if got := update["$set"].(bson.M)["updated"]; got != now {
		t.Errorf("$set updated = %v, want %v", got, now)
	}
	if m.Upsert != nil && *m.Upsert {
		t.Error("value history appends must not upsert")
	}
}
