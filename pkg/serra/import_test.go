package serra

import (
	"strings"
	"testing"
)

const deckboxFixture = "\ufeffCount,Tradelist Count,Name,Edition,Edition Code,Card Number,Condition,Language,Foil,Tags,Printing Note,Scryfall ID\n" +
	"3,1,\"Abandon Reason\",Eldritch Moon,emn,115,Near Mint,Spanish,,,\"\",18c0b3b3\n" +
	"2,0,\"Lightning Bolt\",Magic 2010,m10,146,Good (Lightly Played),English,foil,\"a,b\",\"\",bolt-id\n" +
	"1,0,\"Blank Printing\",,,,,\"English\",,,,blank-id\n" +
	"0,0,\"Zero Count\",,emn,1,,English,,,\"\",zero-id\n"

func TestParseCSVCollectionDeckboxPreset(t *testing.T) {
	rows, err := parseCSVCollection(strings.NewReader(deckboxFixture), importPresets["deckbox"])
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3 (zero count skipped): %+v", len(rows), rows)
	}
	want := []importRow{
		{Line: 2, Name: "Abandon Reason", Set: "emn", CollectorNumber: "115", ScryfallID: "18c0b3b3", Count: 3, Finish: FinishNonfoil, Language: "es", Condition: "nm"},
		{Line: 3, Name: "Lightning Bolt", Set: "m10", CollectorNumber: "146", ScryfallID: "bolt-id", Count: 2, Finish: FinishFoil, Language: "en", Condition: "lp"},
		{Line: 4, Name: "Blank Printing", Set: "", CollectorNumber: "", ScryfallID: "blank-id", Count: 1, Finish: FinishNonfoil, Language: "en", Condition: "nm"},
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestParseCSVCollectionGenericColumns(t *testing.T) {
	cols := csvImportColumns{Name: "Card", Set: "SetCode", Number: "No", Count: "Qty", Foil: "Foil?", Language: "Lang", Condition: "Cond", ScryfallID: "scry"}
	input := "qty,SETCODE,card,no,lang,cond,foil?,scry,extra\n" +
		"1,OGW,Reality Smasher,5,German,Played,etched,id-1,ignored\n" +
		"2,OGW,Thought-Knot Seer,9,French,Heavily Played,non-foil,id-2,ignored\n"
	rows, err := parseCSVCollection(strings.NewReader(input), cols)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	if rows[0].Set != "ogw" || rows[0].Finish != FinishEtched || rows[0].Language != "de" || rows[0].Condition != "mp" {
		t.Errorf("unexpected normalized row: %+v", rows[0])
	}
	if rows[1].Finish != FinishNonfoil || rows[1].Language != "fr" || rows[1].Condition != "hp" || rows[1].Count != 2 {
		t.Errorf("unexpected normalized row: %+v", rows[1])
	}
}

func TestParseCSVCollectionWithoutOptionalColumns(t *testing.T) {
	cols := csvImportColumns{Set: "set", Number: "number"}
	input := "set,number\nusg,17\n"
	rows, err := parseCSVCollection(strings.NewReader(input), cols)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rows) != 1 || rows[0].Count != 1 || rows[0].Language != DefaultLanguage || rows[0].Condition != DefaultCondition || rows[0].Finish != FinishNonfoil {
		t.Errorf("unexpected defaults: %+v", rows[0])
	}
}

func TestParseCSVCollectionErrors(t *testing.T) {
	deckbox := importPresets["deckbox"]
	tests := map[string]struct {
		cols  csvImportColumns
		input string
	}{
		"empty":                      {deckbox, ""},
		"missing column":             {deckbox, "Count,Name\n1,Thing\n"},
		"no identifier":              {deckbox, "Name,Scryfall ID\nThing,\n"},
		"bad count":                  {deckbox, "Count,Name,Edition Code,Card Number,Scryfall ID,Foil,Language,Condition\nmany,A,set,1,id,,,\n"},
		"negative count":             {deckbox, "Count,Name,Edition Code,Card Number,Scryfall ID,Foil,Language,Condition\n-1,A,set,1,id,,,\n"},
		"unknown foil":               {deckbox, "Count,Name,Edition Code,Card Number,Scryfall ID,Foil,Language,Condition\n1,A,set,1,id,glitter,,\n"},
		"missing set":                {csvImportColumns{Name: "Name", Set: "Set", Number: "Number"}, "Name,Number\nA,1\n"},
		"missing identifier columns": {csvImportColumns{Name: "Name"}, "Name\nA\n"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := parseCSVCollection(strings.NewReader(tc.input), tc.cols); err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}

func TestImportValueNormalization(t *testing.T) {
	finishes := map[string]string{
		"": FinishNonfoil, "non-foil": FinishNonfoil, "foil": FinishFoil, "etched": FinishEtched, "yes": FinishFoil, "false": FinishNonfoil,
	}
	for in, want := range finishes {
		got, err := normalizeImportFinish(in)
		if err != nil || got != want {
			t.Errorf("normalizeImportFinish(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	languages := map[string]string{"": "en", "Spanish": "es", "English": "en", "Chinese": "zhs", "Turkish": "turkish"}
	for in, want := range languages {
		if got := normalizeImportLanguage(in); got != want {
			t.Errorf("normalizeImportLanguage(%q) = %q, want %q", in, got, want)
		}
	}
	conditions := map[string]string{"": "nm", "Mint": "nm", "Good (Lightly Played)": "lp", "Played": "mp", "Heavily Played": "hp", "Poor": "dmg", "weird": "weird"}
	for in, want := range conditions {
		if got := normalizeImportCondition(in); got != want {
			t.Errorf("normalizeImportCondition(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := normalizeImportFinish("glitter"); err == nil {
		t.Error("expected error for unknown finish")
	}
}
