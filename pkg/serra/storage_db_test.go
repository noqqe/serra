package serra

import (
	"context"
	"slices"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestStorageConnectAndDisconnect(t *testing.T) {
	testDB(t) // skips without a test database, and cleans up after

	var client StorageClient
	_, stderr := captureOutput(t, func() {
		client = storageConnect()
	})
	if stderr != "" {
		t.Errorf("unexpected warnings on an empty database: %q", stderr)
	}
	if err := client.Ping(context.TODO(), nil); err != nil {
		t.Fatalf("ping after storageConnect: %v", err)
	}
	if err := storageDisconnect(client); err != nil {
		t.Errorf("storageDisconnect = %v, want nil", err)
	}
	if err := storageDisconnect(client); err == nil {
		t.Error("second storageDisconnect = nil, want error for an already disconnected client")
	}
}

func TestStorageConnectRunsSchemaCheck(t *testing.T) {
	client := testDB(t)
	if err := client.setSchemaVersion(CurrentSchemaVersion + 1); err != nil {
		t.Fatal(err)
	}
	stderr := expectFatal(t, func() { storageConnect() })
	if !strings.Contains(stderr, "is newer than this version of serra supports") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestStorageConnectFatalOnInvalidURI(t *testing.T) {
	testDB(t)
	t.Setenv("MONGODB_URI", "notmongo://nowhere")
	stderr := expectFatal(t, func() { storageConnect() })
	if !strings.Contains(stderr, "Could not connect to mongodb at notmongo://nowhere") {
		t.Errorf("stderr = %q", stderr)
	}
}

func c1IndexNames(t *testing.T, coll *mongo.Collection) []string {
	t.Helper()
	specs, err := coll.Indexes().ListSpecifications(context.TODO())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return names
}

func TestEnsureIndexes(t *testing.T) {
	client := testDB(t)
	db := client.Database(databaseName)
	cards := db.Collection("cards")

	// A stale index from older versions that should be dropped.
	if _, err := cards.Indexes().CreateOne(context.TODO(), mongo.IndexModel{Keys: bson.D{{"collector_number", 1}}}); err != nil {
		t.Fatal(err)
	}

	stdout, _ := captureOutput(t, func() {
		if err := client.ensureIndexes(); err != nil {
			t.Errorf("ensureIndexes = %v", err)
		}
	})
	if !strings.Contains(stdout, "Dropped stale index collector_number_1 on cards") {
		t.Errorf("stdout = %q, want drop notice", stdout)
	}

	for _, name := range []string{"cards", "inventory"} {
		names := c1IndexNames(t, db.Collection(name))
		if !slices.Contains(names, "set_1_collectornumber_1") {
			t.Errorf("%s indexes = %v, want set_1_collectornumber_1", name, names)
		}
		if slices.Contains(names, "collector_number_1") {
			t.Errorf("%s still has stale index: %v", name, names)
		}
	}

	// Idempotent: a second run neither fails nor reports anything.
	stdout, _ = captureOutput(t, func() {
		if err := client.ensureIndexes(); err != nil {
			t.Errorf("second ensureIndexes = %v", err)
		}
	})
	if stdout != "" {
		t.Errorf("second run printed %q, want nothing", stdout)
	}
}

func TestFindHistoryEndpoints(t *testing.T) {
	client := testDB(t)
	coll := client.Database(databaseName).Collection("inventory")

	docs := []any{
		bson.M{"_id": "long", "card_id": "c1", "value_history": []PriceEntry{{Usd: 1}, {Usd: 2}, {Usd: 3}, {Usd: 4}}},
		bson.M{"_id": "short", "card_id": "c2", "value_history": []PriceEntry{{Usd: 7}}},
		bson.M{"_id": "empty", "card_id": "c3", "value_history": []PriceEntry{}},
	}
	if _, err := coll.InsertMany(context.TODO(), docs); err != nil {
		t.Fatal(err)
	}

	got, err := findHistoryEndpoints(coll, "value_history", -3)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]historyEndpoint{}
	for _, e := range got {
		byID[e.ID] = e
	}
	if len(byID) != 3 {
		t.Fatalf("got %d endpoints, want 3: %+v", len(byID), got)
	}

	long := byID["long"]
	if long.CardID != "c1" || long.Old == nil || long.Current == nil || long.Old.Usd != 2 || long.Current.Usd != 4 {
		t.Errorf("long = %+v (old %v, current %v), want old 2 current 4", long, long.Old, long.Current)
	}
	short := byID["short"]
	if short.Old != nil || short.Current == nil || short.Current.Usd != 7 {
		t.Errorf("short = old %v current %v, want old nil current 7", short.Old, short.Current)
	}
	empty := byID["empty"]
	if empty.Old != nil || empty.Current != nil {
		t.Errorf("empty = old %v current %v, want both nil", empty.Old, empty.Current)
	}

	// Positive indexes count from the start.
	got, err = findHistoryEndpoints(coll, "value_history", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.ID == "long" && (e.Old == nil || e.Old.Usd != 1) {
			t.Errorf("index 0 old = %v, want usd 1", e.Old)
		}
	}
}
