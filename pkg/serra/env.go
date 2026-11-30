package serra

import (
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
