package serra

import (
	"fmt"
	"os"
)

const EUR = "€"
const USD = "$"

func getMongoDBURI() string {
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		fatal("MONGODB_URI is not set, e.g. export MONGODB_URI='mongodb://localhost:27017'")
	}

	return uri
}

// Returns configured human readable name for
// the configured currency of the user
func getCurrency() string {
	switch os.Getenv("SERRA_CURRENCY") {
	case "EUR":
		return EUR
	case "USD":
		return USD
	default:
		printWarn("SERRA_CURRENCY is not set, assuming USD")
		return "$"
	}
}

// formatPrice renders a value with the currency sign in front, e.g. $1.20.
func formatPrice(v float64) string {
	return fmt.Sprintf("%s%.2f", getCurrency(), v)
}

// formatPriceDelta renders a signed difference with the currency sign
// between sign and number, e.g. +$1.20 / -€0.35.
func formatPriceDelta(v float64) string {
	sign := "+"
	if v < 0 {
		sign = "-"
		v = -v
	}
	return sign + formatPrice(v)
}
