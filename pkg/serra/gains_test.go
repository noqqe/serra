package serra

import (
	"math"
	"testing"
)

func TestHistoricValue(t *testing.T) {
	p := PriceEntry{Usd: 1.5, Eur: 2.5, UsdFoil: 9, EurFoil: 9}
	t.Setenv("SERRA_CURRENCY", "USD")
	if got := historicValue(p); got != 1.5 {
		t.Errorf("historicValue() USD = %v", got)
	}
	t.Setenv("SERRA_CURRENCY", "EUR")
	if got := historicValue(p); got != 2.5 {
		t.Errorf("historicValue() EUR = %v", got)
	}
}

func TestRateAt(t *testing.T) {
	tests := []struct {
		name    string
		history []float64
		old     int
		limit   float64
		want    gainRate
		ok      bool
	}{
		{"empty", nil, 0, 0, gainRate{}, false},
		{"since beginning", []float64{2, 3, 4}, 0, 0, gainRate{Old: 2, Current: 4, Rate: 100}, true},
		{"since last update", []float64{2, 3, 4}, -2, 0, gainRate{Old: 3, Current: 4, Rate: 100.0/3 + 0}, true},
		{"loss", []float64{10, 5}, 0, 0, gainRate{Old: 10, Current: 5, Rate: -50}, true},
		{"single entry since beginning", []float64{5}, 0, 0, gainRate{Old: 5, Current: 5, Rate: 0}, true},
		{"single entry since last update", []float64{5}, -2, 0, gainRate{}, false},
		{"old index past end", []float64{1, 2}, 5, 0, gainRate{}, false},
		{"old value at limit", []float64{1, 2}, 0, 1, gainRate{}, false},
		{"old value below limit", []float64{0.5, 2}, 0, 1, gainRate{}, false},
		{"old value above limit", []float64{1.5, 3}, 0, 1, gainRate{Old: 1.5, Current: 3, Rate: 100}, true},
		{"zero old value", []float64{0, 3}, 0, 0, gainRate{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := rateAt(tt.history, tt.old, tt.limit)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if got.Old != tt.want.Old || got.Current != tt.want.Current || math.Abs(got.Rate-tt.want.Rate) > 1e-9 {
				t.Errorf("rateAt() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
