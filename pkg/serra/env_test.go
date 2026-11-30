package serra

import (
	"os"
	"strings"
	"testing"
)

func TestGetMongoDBURI(t *testing.T) {
	t.Setenv("MONGODB_URI", "mongodb://example:27017")
	if got := getMongoDBURI(); got != "mongodb://example:27017" {
		t.Errorf("getMongoDBURI() = %q", got)
	}
}

func TestGetMongoDBURIUnsetIsFatal(t *testing.T) {
	t.Setenv("MONGODB_URI", "")
	stderr := expectFatal(t, func() { getMongoDBURI() })
	if !strings.Contains(stderr, "MONGODB_URI is not set") {
		t.Errorf("stderr = %q, want a hint about MONGODB_URI", stderr)
	}
}

func TestGetCurrency(t *testing.T) {
	tests := []struct {
		env      string
		want     string
		wantWarn bool
	}{
		{"EUR", "€", false},
		{"USD", "$", false},
		{"", "$", true},
		{"GBP", "$", true},
		{"eur", "$", true}, // case sensitive
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			t.Setenv("SERRA_CURRENCY", tt.env)
			var got string
			_, stderr := captureOutput(t, func() { got = getCurrency() })
			if got != tt.want {
				t.Errorf("getCurrency() = %q, want %q", got, tt.want)
			}
			if warned := strings.Contains(stderr, "SERRA_CURRENCY is not set"); warned != tt.wantWarn {
				t.Errorf("warned = %v, want %v (stderr %q)", warned, tt.wantWarn, stderr)
			}
		})
	}
}

func TestGetCurrencyUnsetVariable(t *testing.T) {
	t.Setenv("SERRA_CURRENCY", "x") // registers restore
	os.Unsetenv("SERRA_CURRENCY")
	var got string
	captureOutput(t, func() { got = getCurrency() })
	if got != USD {
		t.Errorf("getCurrency() = %q, want %q", got, USD)
	}
}

func TestFormatPrice(t *testing.T) {
	tests := []struct {
		cur  string
		v    float64
		want string
	}{
		{"USD", 1.2, "$1.20"},
		{"USD", 0, "$0.00"},
		{"USD", 1234.567, "$1234.57"},
		{"EUR", 0.355, "€0.35"}, // %.2f rounding of the float
		{"EUR", -3, "€-3.00"},
	}
	for _, tt := range tests {
		t.Setenv("SERRA_CURRENCY", tt.cur)
		if got := formatPrice(tt.v); got != tt.want {
			t.Errorf("formatPrice(%v) [%s] = %q, want %q", tt.v, tt.cur, got, tt.want)
		}
	}
}

func TestFormatPriceDelta(t *testing.T) {
	tests := []struct {
		cur  string
		v    float64
		want string
	}{
		{"USD", 1.2, "+$1.20"},
		{"USD", 0, "+$0.00"},
		{"USD", -1.2, "-$1.20"},
		{"EUR", -0.35, "-€0.35"},
		{"EUR", 12, "+€12.00"},
	}
	for _, tt := range tests {
		t.Setenv("SERRA_CURRENCY", tt.cur)
		if got := formatPriceDelta(tt.v); got != tt.want {
			t.Errorf("formatPriceDelta(%v) [%s] = %q, want %q", tt.v, tt.cur, got, tt.want)
		}
	}
}
