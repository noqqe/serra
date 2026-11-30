package serra

import (
	"encoding/json"
	"testing"
)

func TestFinishName(t *testing.T) {
	tests := map[string]string{FinishNonfoil: "Non-foil", FinishFoil: "Foil", FinishEtched: "Etched", "": "Non-foil", "weird": "Non-foil"}
	for in, want := range tests {
		if got := finishName(in); got != want {
			t.Errorf("finishName(%q) = %q, want %q", in, got, want)
		}
	}
}

// aExportCards returns two owned cards covering every finish, a
// non-default language/condition and an entry with zero copies.
func aExportCards() []OwnedCard {
	elves := OwnedCard{Card: testCard("usg", "17")}
	elves.Name = "Llanowar Elves"
	elves.SetName = "Urza's Saga"
	elves.CardmarketID = 1234
	elves.Entries = []InventoryEntry{
		{Finish: FinishNonfoil, Language: "en", Condition: "nm", Count: 2},
		{Finish: FinishFoil, Language: "de", Condition: "lp", Count: 1},
		{Finish: FinishNonfoil, Language: "en", Condition: "hp", Count: 0},
	}
	bolt := OwnedCard{Card: testCard("sld", "99")}
	bolt.Name = "Lightning Bolt, Again"
	bolt.SetName = "Secret Lair"
	bolt.Entries = []InventoryEntry{{Finish: FinishEtched, Language: "ja", Condition: "mp", Count: 3}}
	return []OwnedCard{elves, bolt}
}

func TestExportTCGPowertools(t *testing.T) {
	out, _ := captureOutput(t, func() { exportTCGPowertools(aExportCards()) })
	want := "quantity,cardmarketId,name,set,condition,language,isFoil,isPlayset,price,comment\n" +
		"2,1234,Llanowar Elves,Urza's Saga,NM,English,false,false,1.00,\n" +
		"1,1234,Llanowar Elves,Urza's Saga,LP,German,true,false,2.00,\n" +
		"3,0,Lightning Bolt, Again,Secret Lair,MP,Japanese,true,false,3.00,\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestExportTCGPowertoolsEmpty(t *testing.T) {
	out, _ := captureOutput(t, func() { exportTCGPowertools(nil) })
	if out != "quantity,cardmarketId,name,set,condition,language,isFoil,isPlayset,price,comment\n" {
		t.Errorf("got %q, want only the header", out)
	}
}

func TestExportMoxfield(t *testing.T) {
	t.Setenv("SERRA_CURRENCY", "EUR")
	out, _ := captureOutput(t, func() { exportMoxfield(aExportCards()) })
	// encoding/csv quotes the name containing a comma.
	want := "Count,Name,Edition,Condition,Language,Finish,Collector Number,Alter,Proxy,Purchase Price\n" +
		"2,Llanowar Elves,usg,NM,English,Non-foil,17,FALSE,FALSE,0.50\n" +
		"1,Llanowar Elves,usg,LP,German,Foil,17,FALSE,FALSE,1.50\n" +
		"3,\"Lightning Bolt, Again\",sld,MP,Japanese,Etched,99,FALSE,FALSE,0.00\n"
	if out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestExportJSON(t *testing.T) {
	cards := aExportCards()
	out, _ := captureOutput(t, func() { exportJSON(cards) })
	var got []OwnedCard
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out)
	}
	if len(got) != 2 || got[0].Name != "Llanowar Elves" || got[0].Count != cards[0].Count ||
		len(got[0].Entries) != 3 || got[1].Entries[0].Finish != FinishEtched || got[0].Prices.Usd != 1 {
		t.Errorf("round-tripped cards differ: %+v", got)
	}

	out, _ = captureOutput(t, func() { exportJSON(nil) })
	if out != "null\n" {
		t.Errorf("exportJSON(nil) = %q", out)
	}
}
