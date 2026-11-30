package serra

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchBulkDownloadURL(t *testing.T) {
	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bulk-data" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"object":"list","data":[
			{"type":"oracle_cards","jsonl_download_uri":"https://example/oracle.jsonl.gz"},
			{"type":"default_cards","jsonl_download_uri":"https://example/default.jsonl.gz"},
			{"type":"all_cards","jsonl_download_uri":"https://example/all.jsonl.gz"}]}`)
	}))
	got, err := fetchBulkDownloadURL()
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example/default.jsonl.gz" {
		t.Errorf("fetchBulkDownloadURL() = %q", got)
	}
}

func TestFetchBulkDownloadURLNoDefaultCards(t *testing.T) {
	fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"type":"oracle_cards","jsonl_download_uri":"x"}]}`)
	}))
	got, err := fetchBulkDownloadURL()
	if err != nil || got != "" {
		t.Errorf("fetchBulkDownloadURL() = (%q, %v), want empty", got, err)
	}
}

func TestFetchBulkDownloadURLFatal(t *testing.T) {
	t.Run("invalid json", func(t *testing.T) {
		fakeScryfall(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `nope`)
		}))
		if stderr := expectFatal(t, func() { fetchBulkDownloadURL() }); !strings.Contains(stderr, "Could not parse bulk data info") {
			t.Errorf("stderr = %q", stderr)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		aUnreachableScryfall(t)
		if stderr := expectFatal(t, func() { fetchBulkDownloadURL() }); !strings.Contains(stderr, "Could not fetch bulk data info") {
			t.Errorf("stderr = %q", stderr)
		}
	})
}

func TestDownloadBulkData(t *testing.T) {
	// downloadBulkData writes to the system temp dir; keep it inside the test's.
	t.Setenv("TMPDIR", t.TempDir())
	payload := []byte("pretend this is gzip\x00\x01")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(payload)
	}))
	defer srv.Close()

	path, err := downloadBulkData(srv.URL + "/default.jsonl.gz")
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Errorf("downloaded %q, want %q", got, payload)
	}
}

func TestDownloadBulkDataFatal(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Run("non-200", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		defer srv.Close()
		stderr := expectFatal(t, func() { downloadBulkData(srv.URL) })
		if !strings.Contains(stderr, "status 404") {
			t.Errorf("stderr = %q", stderr)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		if stderr := expectFatal(t, func() { downloadBulkData(srv.URL) }); !strings.Contains(stderr, "Could not download bulk data") {
			t.Errorf("stderr = %q", stderr)
		}
	})
}

// aWriteGzip writes content gzip-compressed to a file in a temp dir.
func aWriteGzip(t *testing.T, content string) string {
	t.Helper()
	var b bytes.Buffer
	gw := gzip.NewWriter(&b)
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bulk.jsonl.gz")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadBulkFile(t *testing.T) {
	path := aWriteGzip(t, `{"id":"a","name":"One","set":"usg","collector_number":"1","prices":{"usd":"1.00"}}

  {"id":"b","name":"Two","set":"usg","collector_number":"2","prices":{"usd":null}}
`)
	cards, err := loadBulkFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 {
		t.Fatalf("got %d cards, want 2 (blank lines skipped)", len(cards))
	}
	if cards[0].ID != "a" || cards[0].Prices.Usd != 1 || cards[1].Name != "Two" || cards[1].CollectorNumber != "2" {
		t.Errorf("unexpected cards %+v / %+v", cards[0], cards[1])
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("loadBulkFile should remove the file afterwards, stat err = %v", err)
	}
}

func TestLoadBulkFileErrors(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		if _, err := loadBulkFile(filepath.Join(t.TempDir(), "nope.gz")); err == nil {
			t.Error("expected an error")
		}
	})
	t.Run("not gzip", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "plain.jsonl")
		os.WriteFile(path, []byte(`{"id":"a"}`), 0o600)
		if _, err := loadBulkFile(path); err == nil {
			t.Error("expected an error")
		}
	})
	t.Run("invalid json line", func(t *testing.T) {
		path := aWriteGzip(t, "{\"id\":\"a\"}\n{broken\n")
		cards, err := loadBulkFile(path)
		if err == nil {
			t.Error("expected an error")
		}
		if cards != nil {
			t.Errorf("cards = %+v, want nil on error", cards)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		cards, err := loadBulkFile(aWriteGzip(t, ""))
		if err != nil || len(cards) != 0 {
			t.Errorf("loadBulkFile(empty) = (%v, %v)", cards, err)
		}
	})
}

func TestBulkCardIndex(t *testing.T) {
	first := testCard("usg", "17")
	dupe := testCard("usg", "17")
	dupe.ID = "dupe"
	other := testCard("mmq", "17")
	cards := []Card{first, dupe, other}

	index := newBulkCardIndex(cards)
	if len(index) != 2 {
		t.Errorf("index has %d entries, want 2", len(index))
	}

	got, err := index.get("usg", "17")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != first.ID {
		t.Errorf("get(usg/17).ID = %q, want first match %q", got.ID, first.ID)
	}
	if got != &cards[0] {
		t.Error("index should point into the original slice, not a copy")
	}

	if got, err := index.get("mmq", "17"); err != nil || got.ID != other.ID {
		t.Errorf("get(mmq/17) = (%+v, %v)", got, err)
	}

	got, err = index.get("usg", "18")
	if err == nil || !strings.Contains(err.Error(), "usg/18 not found in bulk data") {
		t.Errorf("err = %v", err)
	}
	if got == nil || got.ID != "" {
		t.Errorf("missing card = %+v, want empty card", got)
	}

	if _, err := newBulkCardIndex(nil).get("usg", "17"); err == nil {
		t.Error("expected an error from an empty index")
	}
}

// aTempDirEntries lists what is left in dir.
func aTempDirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

// A full download + load cycle (what every `serra update` does) must leave
// nothing behind in the temp dir - no file, and no directory either.
func TestDownloadAndLoadBulkDataLeavesNoTempFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte(`{"id":"x","set":"usg","collector_number":"1"}` + "\n"))
	zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(gz.Bytes())
	}))
	defer srv.Close()

	path, err := downloadBulkData(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	cards, err := loadBulkFile(path)
	if err != nil || len(cards) != 1 {
		t.Fatalf("loadBulkFile = (%d cards, %v), want 1 card", len(cards), err)
	}
	if left := aTempDirEntries(t, tmp); len(left) != 0 {
		t.Errorf("temp dir still holds %v after download + load", left)
	}
}

// A failed download must not leave a partial file behind.
func TestDownloadBulkDataFailureLeavesNoTempFiles(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	expectFatal(t, func() { downloadBulkData(srv.URL) })
	if left := aTempDirEntries(t, tmp); len(left) != 0 {
		t.Errorf("temp dir still holds %v after a failed download", left)
	}
}
