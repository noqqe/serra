package serra

import (
	"reflect"
	"testing"
)

func TestSetsFromCards(t *testing.T) {
	mk := func(set, setName, release, number string, usd float64, count, foil, etched int64) OwnedCard {
		c := bOwned(set, number, count, foil, etched)
		c.SetName = setName
		c.ReleasedAt = release
		c.Prices.Usd = usd
		return c
	}
	owned := []OwnedCard{
		// Urza's Saga: 2*1 + (1*2 foil) = 4, 3 copies; + 1*10 = 10, 1 copy
		mk("usg", "Urza's Saga", "1998-10-12", "1", 1, 2, 1, 0),
		mk("usg", "Urza's Saga", "1998-10-12", "2", 10, 1, 0, 0),
		// Alpha: 1*3 etched = 3, 1 copy
		mk("lea", "Limited Edition Alpha", "1993-08-05", "1", 0, 0, 0, 1),
		// Mercadian Masques: 5*1 = 5
		mk("mmq", "Mercadian Masques", "1999-10-04", "1", 1, 5, 0, 0),
	}

	want := map[string]SetsResult{
		"usg": {ID: "Urza's Saga", Code: "usg", Value: 14, Count: 4, Unique: 2, Release: "1998-10-12"},
		"lea": {ID: "Limited Edition Alpha", Code: "lea", Value: 3, Count: 1, Unique: 1, Release: "1993-08-05"},
		"mmq": {ID: "Mercadian Masques", Code: "mmq", Value: 5, Count: 5, Unique: 1, Release: "1999-10-04"},
	}

	codes := func(sets []SetsResult) []string {
		out := []string{}
		for _, s := range sets {
			out = append(out, s.Code)
		}
		return out
	}

	tests := []struct {
		sortBy string
		order  []string
	}{
		{"release", []string{"lea", "usg", "mmq"}},
		{"", []string{"lea", "usg", "mmq"}},
		{"value", []string{"lea", "mmq", "usg"}},
	}
	for _, tt := range tests {
		t.Run("sort="+tt.sortBy, func(t *testing.T) {
			got := setsFromCards(owned, tt.sortBy)
			if !reflect.DeepEqual(codes(got), tt.order) {
				t.Fatalf("order = %v, want %v", codes(got), tt.order)
			}
			for _, s := range got {
				if !reflect.DeepEqual(s, want[s.Code]) {
					t.Errorf("set %s = %+v, want %+v", s.Code, s, want[s.Code])
				}
			}
		})
	}

	t.Run("empty", func(t *testing.T) {
		if got := setsFromCards(nil, ""); len(got) != 0 {
			t.Errorf("got %v, want no sets", got)
		}
	})

	t.Run("EUR", func(t *testing.T) {
		t.Setenv("SERRA_CURRENCY", "EUR")
		// 2*0.5 + 1*1.5 foil; etched has no EUR price
		got := setsFromCards([]OwnedCard{bOwned("usg", "1", 2, 1, 4)}, "")
		if len(got) != 1 || got[0].Value != 2.5 || got[0].Count != 7 {
			t.Errorf("got %+v, want value 2.5 and count 7", got)
		}
	})
}
