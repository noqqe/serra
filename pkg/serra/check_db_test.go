package serra

import (
	"strings"
	"testing"
)

func TestCheckCardPresent(t *testing.T) {
	client := testDB(t)
	c := testCard("usg", "17")
	c.Name = "Llanowar Elves"
	c.ScryfallURI = "https://scryfall.com/card/usg/17?utm_source=api"
	c2Own(t, client, c, FinishFoil, "de", "lp", 1)

	var err error
	out, _ := captureOutput(t, func() { err = checkCard(client, "usg/17", false) })
	if err != nil {
		t.Fatal(err)
	}
	want := `PRESENT usg/17 "Llanowar Elves" (common, $1.00) https://scryfall.com/card/usg/17`
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestCheckCardMissing(t *testing.T) {
	client := testDB(t)
	hits := c2FakeCards(t, "usg/17")

	out, _ := captureOutput(t, func() { checkCard(client, "usg/17", false) })
	if strings.TrimSpace(out) != `MISSING "usg/17"` {
		t.Errorf("output = %q", out)
	}
	if hits.Load() != 0 {
		t.Error("check without --detail must not query scryfall")
	}
}

func TestCheckCardMissingDetail(t *testing.T) {
	client := testDB(t)
	hits := c2FakeCards(t, "usg/17")

	out, _ := captureOutput(t, func() { checkCard(client, "usg/17", true) })
	if !strings.HasPrefix(out, `MISSING usg/17 "Scry usg/17" (rare, $1.50)`) {
		t.Errorf("output = %q", out)
	}
	if hits.Load() != 1 {
		t.Errorf("scryfall hits = %d, want 1", hits.Load())
	}
}

func TestCheckCardInvalidID(t *testing.T) {
	client := testDB(t)
	var err error
	captureOutput(t, func() { err = checkCard(client, "usg", false) })
	if err == nil {
		t.Error("expected error for invalid card id")
	}
}
