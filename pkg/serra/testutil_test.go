package serra

// Shared test scaffolding. Everything in here is used by more than one
// *_test.go file.
//
// Tests come in two flavours:
//
//   - plain unit tests, which need nothing but `go test ./...`
//   - database tests, which call testDB(t) and are skipped unless
//     SERRA_TEST_MONGODB_URI points at a MongoDB that may be wiped
//     (`task test:integration` starts a throwaway one).
//
// Database tests never touch the real collection: TestMain points
// databaseName at serra_test and only ever hands SERRA_TEST_MONGODB_URI -
// never the user's own MONGODB_URI - to storageConnect().

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	fatihcolor "github.com/fatih/color"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// testDatabaseName is unique per test process, so concurrent runs (several
// packages, or several checkouts) against one MongoDB cannot wipe each
// other's data.
var testDatabaseName = fmt.Sprintf("serra_test_%d", os.Getpid())

// fixedTime is a stable timestamp for price entries and history fixtures.
var fixedTime = time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	// Plain strings make output assertions readable and stable.
	fatihcolor.NoColor = true

	databaseName = testDatabaseName

	// Never let a test reach the database the user's shell points at.
	os.Unsetenv("MONGODB_URI")
	if uri := os.Getenv("SERRA_TEST_MONGODB_URI"); uri != "" {
		os.Setenv("MONGODB_URI", uri)
	}

	// Default currency, so getCurrency() does not warn in every test.
	os.Setenv("SERRA_CURRENCY", "USD")

	// Keep machines with speakers quiet while add/remove tests run.
	muteSounds = true

	os.Exit(m.Run())
}

// outputMu serialises captureOutput, since it swaps process-wide os.Stdout
// and os.Stderr.
var outputMu sync.Mutex

// captureOutput runs fn with os.Stdout and os.Stderr redirected and returns
// what was written to each.
func captureOutput(t *testing.T, fn func()) (stdout, stderr string) {
	t.Helper()
	outputMu.Lock()
	defer outputMu.Unlock()

	origOut, origErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); io.Copy(&outBuf, outR) }()
	go func() { defer wg.Done(); io.Copy(&errBuf, errR) }()

	defer func() {
		outW.Close()
		errW.Close()
		wg.Wait()
		os.Stdout, os.Stderr = origOut, origErr
	}()

	fn()

	// Close here (not only in the defer) so the buffers are complete
	// before they are read below. The deferred Close is then a no-op.
	outW.Close()
	errW.Close()
	wg.Wait()
	os.Stdout, os.Stderr = origOut, origErr
	return outBuf.String(), errBuf.String()
}

// fatalExit is what exit() panics with while expectFatal is active.
type fatalExit struct{ code int }

// expectFatal runs fn, expecting it to call fatal(). It returns the
// stderr output, and fails the test if fn returns without exiting.
func expectFatal(t *testing.T, fn func()) string {
	t.Helper()
	orig := exit
	exit = func(code int) { panic(fatalExit{code}) }
	defer func() { exit = orig }()

	exited := false
	_, stderr := captureOutput(t, func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(fatalExit); !ok {
					panic(r)
				}
				exited = true
			}
		}()
		fn()
	})
	if !exited {
		t.Fatalf("expected fatal(), but function returned normally (stderr: %q)", stderr)
	}
	return stderr
}

// testDB returns a client connected to an empty serra_test_<pid> database, or
// skips the test if no test database is configured. The database is
// dropped again when the test ends.
func testDB(t *testing.T) StorageClient {
	t.Helper()
	uri := os.Getenv("SERRA_TEST_MONGODB_URI")
	if uri == "" {
		t.Skip("SERRA_TEST_MONGODB_URI not set; run `task test:integration`")
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("connecting to test database: %v", err)
	}
	sc := StorageClient{client}
	db := client.Database(databaseName)
	if err := db.Drop(context.TODO()); err != nil {
		t.Fatalf("dropping test database: %v", err)
	}
	t.Cleanup(func() {
		db.Drop(context.TODO())
		client.Disconnect(context.TODO())
	})
	return sc
}

// fakeScryfall points scryfallAPI at a test server for the duration of the
// test and returns that server.
func fakeScryfall(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	orig := scryfallAPI
	scryfallAPI = srv.URL
	t.Cleanup(func() {
		scryfallAPI = orig
		srv.Close()
	})
	return srv
}

// testCard returns a fully populated card suitable for most tests.
// Callers override what they care about.
func testCard(set, number string) Card {
	return Card{
		ID:              fmt.Sprintf("id-%s-%s", set, number),
		Name:            fmt.Sprintf("Card %s/%s", set, number),
		Set:             set,
		SetName:         "Set " + set,
		CollectorNumber: number,
		Rarity:          "common",
		Prices:          PriceEntry{Date: bson.NewDateTimeFromTime(fixedTime), Usd: 1, UsdFoil: 2, UsdEtched: 3, Eur: 0.5, EurFoil: 1.5},
	}
}
