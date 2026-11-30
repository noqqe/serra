package serra

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

type BulkIndex struct {
	Object  string `json:"object"`
	HasMore bool   `json:"has_more"`
	Data    []struct {
		Object           string    `json:"object"`
		ID               string    `json:"id"`
		Type             string    `json:"type"`
		UpdatedAt        time.Time `json:"updated_at"`
		URI              string    `json:"uri"`
		Name             string    `json:"name"`
		Description      string    `json:"description"`
		JsonlDownloadURI string    `json:"jsonl_download_uri"`
		CompressedSize   int       `json:"compressed_size"`
	} `json:"data"`
}

func fetchBulkDownloadURL() (string, error) {
	downloadURL := ""

	// Make an HTTP GET request
	resp, err := queryScryfall(scryfallAPI + "/bulk-data")
	if err != nil {
		fatal("Could not fetch bulk data info: %v", err)
	}
	defer resp.Body.Close()

	// Read the response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fatal("Could not read bulk data info: %v", err)
	}

	// Unmarshal the JSON response
	var bulkData BulkIndex
	if err := json.Unmarshal(body, &bulkData); err != nil {
		fatal("Could not parse bulk data info: %v", err)
	}

	// Find and print the unique cards URL
	for _, item := range bulkData.Data {
		if item.Type == "default_cards" {
			downloadURL = item.JsonlDownloadURI
		}
	}

	return downloadURL, nil
}

// downloadBulkData saves the bulk file to a temp file and returns its path.
// The file goes straight into the system temp dir (no directory of its own),
// so the os.Remove in loadBulkFile leaves nothing behind.
func downloadBulkData(downloadURL string) (string, error) {
	tempFile, err := os.CreateTemp("", "serra-bulk-*.jsonl.gz")
	if err != nil {
		fatal("Could not create temporary file: %v", err)
		return "", err
	}
	defer tempFile.Close()

	// Anything below that fails leaves a partial file; don't keep it.
	ok := false
	defer func() {
		if !ok {
			os.Remove(tempFile.Name())
		}
	}()

	resp, err := http.Get(downloadURL)
	if err != nil {
		fatal("Could not download bulk data: %v", err)
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fatal("Could not download bulk data, Scryfall answered with status %d", resp.StatusCode)
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	if _, err := io.Copy(tempFile, resp.Body); err != nil {
		fatal("Could not save bulk data: %v", err)
		return "", err
	}
	// Close explicitly so a failed flush is reported, not swallowed by the
	// deferred Close.
	if err := tempFile.Close(); err != nil {
		fatal("Could not save bulk data: %v", err)
		return "", err
	}

	ok = true
	return tempFile.Name(), nil
}

func loadBulkFile(gzipFilePath string) ([]Card, error) {
	// Open gzip file
	f, err := os.Open(gzipFilePath)
	if err != nil {
		return nil, err
	}
	defer func() {
		f.Close()
		_ = os.Remove(gzipFilePath)
	}()

	// Wrap with gzip reader
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gr.Close()

	// Stream JSONL: one JSON object per line
	scanner := bufio.NewScanner(gr)
	// If your lines can be large, increase the max token size:
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)

	var cards []Card
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var c Card
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return cards, nil
}

// bulkCardIndex maps "set/collectornumber" to its card in the bulk data, so
// update can look up each owned card directly instead of scanning the whole
// bulk file once per inventory entry.
type bulkCardIndex map[string]*Card

func newBulkCardIndex(cards []Card) bulkCardIndex {
	index := make(bulkCardIndex, len(cards))
	for i := range cards {
		key := cards[i].Set + "/" + cards[i].CollectorNumber
		// keep the first match, as a linear scan of the bulk data would
		if _, ok := index[key]; !ok {
			index[key] = &cards[i]
		}
	}
	return index
}

func (index bulkCardIndex) get(setName, collectorNumber string) (*Card, error) {
	if card, ok := index[setName+"/"+collectorNumber]; ok {
		return card, nil
	}
	return &Card{}, fmt.Errorf("Card %s/%s not found in bulk data", setName, collectorNumber)
}
