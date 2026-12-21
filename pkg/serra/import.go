package serra

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// CSV import is deliberately split into a reusable parser plus a small set of
// named column presets. New sites can either use `serra import csv` with
// explicit column flags or add a preset here; no site-specific import logic is
// needed.
type csvImportColumns struct {
	Name       string
	Set        string
	Number     string
	Count      string
	Foil       string
	Language   string
	Condition  string
	ScryfallID string
}

var importPresets = map[string]csvImportColumns{
	"deckbox": {
		Name:       "Name",
		Set:        "Edition Code",
		Number:     "Card Number",
		Count:      "Count",
		Foil:       "Foil",
		Language:   "Language",
		Condition:  "Condition",
		ScryfallID: "Scryfall ID",
	},
}

var (
	importNameCol       string
	importSetCol        string
	importNumberCol     string
	importCountCol      string
	importFoilCol       string
	importLanguageCol   string
	importConditionCol  string
	importScryfallIDCol string
	importDryRun        bool
	importUnique        bool
)

func init() {
	importCmd.Flags().StringVar(&importNameCol, "name-col", "Name", "CSV column containing the card name")
	importCmd.Flags().StringVar(&importSetCol, "set-col", "Set", "CSV column containing the set code (empty to disable)")
	importCmd.Flags().StringVar(&importNumberCol, "number-col", "Collector Number", "CSV column containing the collector number (empty to disable)")
	importCmd.Flags().StringVar(&importCountCol, "count-col", "Count", "CSV column containing the quantity (empty means one copy per row)")
	importCmd.Flags().StringVar(&importFoilCol, "foil-col", "Foil", "CSV column indicating foil/etched finish (empty to disable)")
	importCmd.Flags().StringVar(&importLanguageCol, "language-col", "Language", "CSV column containing language name or code (empty to disable)")
	importCmd.Flags().StringVar(&importConditionCol, "condition-col", "Condition", "CSV column containing condition (empty to disable)")
	importCmd.Flags().StringVar(&importScryfallIDCol, "scryfall-id-col", "Scryfall ID", "CSV column containing the Scryfall printing ID (empty to disable)")
	importCmd.Flags().BoolVar(&importDryRun, "dry-run", false, "Parse and report without writing to the database")
	importCmd.Flags().BoolVar(&importUnique, "unique", false, "Skip variants that already exist in the collection")
	rootCmd.AddCommand(importCmd)
}

var importCmd = &cobra.Command{
	Use:   "import <source> <file.csv>",
	Short: "Import cards from a CSV collection export",
	Long: `Import cards from a CSV collection export.

Sources:
  csv      generic CSV; choose columns with the --*-col flags
  deckbox  Deckbox inventory export preset (Edition Code, Card Number, ...)

Languages and conditions are normalized to serra's vocabulary (ISO language
codes, nm/lp/mp/hp/dmg). Extra columns such as tags, signed or altered art are
ignored. Existing collection data is left untouched unless --unique is passed,
in which case already-owned variants are skipped. Run 'serra update' first to
cache Scryfall cards locally; missing cards are fetched on demand otherwise.`,
	Args:          cobra.ExactArgs(2),
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, args []string) error {
		source := strings.ToLower(strings.TrimSpace(args[0]))
		file := args[1]

		var cols csvImportColumns
		if source == "csv" {
			cols = csvImportColumns{
				Name:       importNameCol,
				Set:        importSetCol,
				Number:     importNumberCol,
				Count:      importCountCol,
				Foil:       importFoilCol,
				Language:   importLanguageCol,
				Condition:  importConditionCol,
				ScryfallID: importScryfallIDCol,
			}
		} else if preset, ok := importPresets[source]; ok {
			cols = preset
		} else {
			return fmt.Errorf("unknown import source %q (supported: csv, deckbox)", args[0])
		}

		f, err := os.Open(file)
		if err != nil {
			return fmt.Errorf("cannot open import file: %w", err)
		}
		defer f.Close()

		rows, err := parseCSVCollection(f, cols)
		if err != nil {
			return fmt.Errorf("cannot parse %s export: %w", source, err)
		}
		var copies int64
		for _, r := range rows {
			copies += r.Count
		}

		if importDryRun {
			printInfo("Dry run: parsed %d rows (%d copies) from %s", len(rows), copies, file)
			printSuccess("Import file is valid; nothing written")
			return nil
		}

		printInfo("Importing %d rows (%d copies) from %s", len(rows), copies, file)
		client := storageConnect()
		defer storageDisconnect(client)
		if err := client.ensureIndexes(); err != nil {
			return err
		}

		result, failures := importRowsToDB(client, rows, importUnique)
		for _, msg := range failures {
			printError("%s", msg)
		}

		printSuccess("Imported %d rows · %d copies · %d variants", result.ImportedRows, result.ImportedCopies, result.ImportedEntries)
		if result.Skipped > 0 {
			printInfo("Skipped %d rows already in collection", result.Skipped)
		}
		if result.Failed > 0 {
			if result.ImportedRows == 0 {
				return fmt.Errorf("no rows imported: %d rows could not be imported", result.Failed)
			}
			printWarn("%d of %d rows could not be imported (unsupported printings or missing references)", result.Failed, len(rows))
		}
		return nil
	},
}

// importRow is one normalized row from an external collection export.
type importRow struct {
	Line            int
	Name            string
	Set             string
	CollectorNumber string
	ScryfallID      string
	Count           int64
	Finish          string
	Language        string
	Condition       string
}

type importResult struct {
	ImportedRows    int
	ImportedCopies  int64
	ImportedEntries int
	Skipped         int
	Failed          int
}

func normalizeHeader(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	return strings.ToLower(strings.TrimSpace(s))
}

// parseCSVCollection reads an arbitrary collection CSV using the configured
// header names. Header matching is case-insensitive; extra columns are ignored.
func parseCSVCollection(r io.Reader, cols csvImportColumns) ([]importRow, error) {
	if cols.ScryfallID == "" && (cols.Set == "" || cols.Number == "") {
		return nil, fmt.Errorf("need --scryfall-id-col or both --set-col and --number-col")
	}

	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	header, err := reader.Read()
	if err != nil {
		if err == io.EOF {
			return nil, fmt.Errorf("empty CSV file")
		}
		return nil, err
	}

	index := make(map[string]int, len(header))
	for i, h := range header {
		index[normalizeHeader(h)] = i
	}
	lookup := func(label, column string) (int, error) {
		if column == "" {
			return -1, nil
		}
		i, ok := index[normalizeHeader(column)]
		if !ok {
			return -1, fmt.Errorf("missing %s column %q", label, column)
		}
		return i, nil
	}

	idxName, err := lookup("name", cols.Name)
	if err != nil {
		return nil, err
	}
	idxSet, err := lookup("set", cols.Set)
	if err != nil {
		return nil, err
	}
	idxNumber, err := lookup("number", cols.Number)
	if err != nil {
		return nil, err
	}
	idxCount, err := lookup("count", cols.Count)
	if err != nil {
		return nil, err
	}
	idxFoil, err := lookup("foil", cols.Foil)
	if err != nil {
		return nil, err
	}
	idxLanguage, err := lookup("language", cols.Language)
	if err != nil {
		return nil, err
	}
	idxCondition, err := lookup("condition", cols.Condition)
	if err != nil {
		return nil, err
	}
	idxScryfallID, err := lookup("scryfall-id", cols.ScryfallID)
	if err != nil {
		return nil, err
	}

	get := func(record []string, i int) string {
		if i < 0 || i >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[i])
	}

	var rows []importRow
	line := 1
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", line, err)
		}

		name := get(record, idxName)
		set := strings.ToLower(get(record, idxSet))
		number := get(record, idxNumber)
		scryfallID := get(record, idxScryfallID)
		if name == "" && set == "" && number == "" && scryfallID == "" {
			continue
		}
		if scryfallID == "" && (set == "" || number == "") {
			return nil, fmt.Errorf("row %d: missing card identifier (need Scryfall ID or set and collector number)", line)
		}

		count := int64(1)
		if idxCount >= 0 {
			raw := get(record, idxCount)
			if raw == "" {
				return nil, fmt.Errorf("row %d: missing count", line)
			}
			count, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || count < 0 {
				return nil, fmt.Errorf("row %d: invalid count %q", line, raw)
			}
		}
		if count == 0 {
			continue
		}

		finish, err := normalizeImportFinish(get(record, idxFoil))
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", line, err)
		}

		rows = append(rows, importRow{
			Line:            line,
			Name:            name,
			Set:             set,
			CollectorNumber: number,
			ScryfallID:      scryfallID,
			Count:           count,
			Finish:          finish,
			Language:        normalizeImportLanguage(get(record, idxLanguage)),
			Condition:       normalizeImportCondition(get(record, idxCondition)),
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("no card rows found")
	}
	return rows, nil
}

func normalizeImportFinish(v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "nonfoil", "non-foil", "non foil", "normal", "regular", "false", "no", "0":
		return FinishNonfoil, nil
	case "foil", "true", "yes", "1":
		return FinishFoil, nil
	case "etched", "etched foil":
		return FinishEtched, nil
	default:
		return "", fmt.Errorf("unknown foil value %q", v)
	}
}

func normalizeImportLanguage(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" {
		return DefaultLanguage
	}
	switch s {
	case "english":
		return "en"
	case "spanish", "español", "espanol":
		return "es"
	case "italian", "italiano":
		return "it"
	case "german", "deutsch":
		return "de"
	case "french", "français", "francais":
		return "fr"
	case "portuguese", "português", "portugues":
		return "pt"
	case "russian":
		return "ru"
	case "japanese":
		return "ja"
	case "korean":
		return "ko"
	case "chinese", "chinese simplified", "simplified chinese":
		return "zhs"
	case "chinese traditional", "traditional chinese":
		return "zht"
	default:
		return s
	}
}

func normalizeImportCondition(v string) string {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" {
		return DefaultCondition
	}
	switch s {
	case "mint", "near mint", "nm":
		return "nm"
	case "good (lightly played)", "lightly played", "good", "lp", "excellent":
		return "lp"
	case "played", "moderately played", "mp":
		return "mp"
	case "heavily played", "heavy played", "hp":
		return "hp"
	case "poor", "damaged", "dmg":
		return "dmg"
	default:
		return s
	}
}

// importRowsToDB resolves each row to cached Scryfall card data and adds the
// copies to the inventory. Missing cards are fetched from Scryfall by ID (or
// set+number when no ID is supplied) and cached. Per-row failures are returned
// for reporting without aborting the whole import.
func importRowsToDB(client StorageClient, rows []importRow, unique bool) (importResult, []string) {
	var result importResult
	var failures []string
	cardsColl := client.getCardsCollection()
	invColl := client.getInventoryCollection()

	ids := make([]string, 0, len(rows))
	seen := make(map[string]struct{})
	for _, row := range rows {
		if row.ScryfallID == "" {
			continue
		}
		if _, ok := seen[row.ScryfallID]; ok {
			continue
		}
		seen[row.ScryfallID] = struct{}{}
		ids = append(ids, row.ScryfallID)
	}
	cached := map[string]Card{}
	if len(ids) > 0 {
		loaded, err := cardsColl.FindCardsByIDs(ids)
		if err != nil {
			return result, []string{fmt.Sprintf("cannot load cached cards: %v", err)}
		}
		cached = loaded
	}
	fetched := map[string]*Card{}

	for _, row := range rows {
		label := row.Name
		if label == "" {
			label = row.ScryfallID
		}
		if label == "" {
			label = row.Set + "/" + row.CollectorNumber
		}

		var card *Card
		if row.ScryfallID != "" {
			if c, ok := cached[row.ScryfallID]; ok {
				cc := c
				card = &cc
			} else if c, ok := fetched[row.ScryfallID]; ok {
				card = c
			} else {
				c, err := fetchCardByID(row.ScryfallID)
				if err != nil {
					result.Failed++
					failures = append(failures, fmt.Sprintf("row %d (%s): %v", row.Line, label, err))
					continue
				}
				if err := cardsColl.UpsertCard(c); err != nil {
					result.Failed++
					failures = append(failures, fmt.Sprintf("row %d (%s): cannot cache card: %v", row.Line, label, err))
					continue
				}
				fetched[row.ScryfallID] = c
				card = c
			}
		} else {
			c, err := cardsColl.FindCardByCollectorNumber(row.Set, row.CollectorNumber)
			if err != nil {
				c, err = fetchCard(row.Set, row.CollectorNumber)
				if err != nil {
					result.Failed++
					failures = append(failures, fmt.Sprintf("row %d (%s): %v", row.Line, label, err))
					continue
				}
				if err := cardsColl.UpsertCard(c); err != nil {
					result.Failed++
					failures = append(failures, fmt.Sprintf("row %d (%s): cannot cache card: %v", row.Line, label, err))
					continue
				}
			}
			card = c
		}

		id := inventoryID(card.ID, row.Finish, row.Language, row.Condition)
		if unique {
			if _, err := invColl.FindInventoryEntry(id); err == nil {
				result.Skipped++
				continue
			}
		}

		snapshot := priceEntryForFinish(card.Prices, row.Finish)
		if _, err := invColl.IncrementInventory(card.ID, card.Set, card.CollectorNumber, row.Finish, row.Language, row.Condition, row.Count, snapshot); err != nil {
			result.Failed++
			failures = append(failures, fmt.Sprintf("row %d (%s): cannot update inventory: %v", row.Line, label, err))
			continue
		}
		result.ImportedRows++
		result.ImportedCopies += row.Count
		result.ImportedEntries++
	}
	return result, failures
}
