package serra

import (
	"strings"
	"testing"
)

func TestRemoveCardDecrements(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c := testCard("usg", "17")
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 3)

	var err error
	out, _ := captureOutput(t, func() { err = removeCard(client, "usg/17", 2) })
	if err != nil {
		t.Fatal(err)
	}
	want := "✓ Removed 2× Card usg/17 (usg/17, common, $1.00) · now 1 in collection"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if e := c2Entry(t, client, inventoryID(c.ID, FinishNonfoil, "en", "nm")); e.Count != 1 {
		t.Errorf("count = %d, want 1", e.Count)
	}
}

func TestRemoveCardToZeroDeletesEntry(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c := testCard("usg", "17")
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 2)

	out, _ := captureOutput(t, func() { removeCard(client, "usg/17", 2) })
	if !strings.Contains(out, "now 0 in collection") {
		t.Errorf("output = %q", out)
	}
	if _, err := client.getInventoryCollection().FindInventoryEntry(inventoryID(c.ID, FinishNonfoil, "en", "nm")); err == nil {
		t.Error("entry should be deleted when its count reaches zero")
	}
	// The cached Scryfall data stays.
	if _, err := client.getCardsCollection().FindCardByID(c.ID); err != nil {
		t.Errorf("card cache entry was removed: %v", err)
	}
}

func TestRemoveCardOnlyTouchesSelectedVariant(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c := testCard("usg", "17")
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, c, FinishFoil, "de", "lp", 2)

	foil, language, condition = true, "de", "lp"
	out, _ := captureOutput(t, func() { removeCard(client, "usg/17", 1) })
	if !strings.Contains(out, "(usg/17, common, $2.00, foil, de, lp)") {
		t.Errorf("output = %q", out)
	}
	if e := c2Entry(t, client, inventoryID(c.ID, FinishFoil, "de", "lp")); e.Count != 1 {
		t.Errorf("foil count = %d, want 1", e.Count)
	}
	if e := c2Entry(t, client, inventoryID(c.ID, FinishNonfoil, "en", "nm")); e.Count != 1 {
		t.Errorf("nonfoil count = %d, want 1 (untouched)", e.Count)
	}
}

func TestRemoveCardNotInCollection(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c := testCard("usg", "17")
	client.getCardsCollection().UpsertCard(&c)

	var err error
	_, stderr := captureOutput(t, func() { err = removeCard(client, "usg/17", 1) })
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(stderr, "✗ Cannot remove Card usg/17 (usg/17, common, $1.00) · not in collection") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRemoveCardNotEnoughCopies(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	c := testCard("usg", "17")
	c2Own(t, client, c, FinishNonfoil, "en", "nm", 1)

	var err error
	_, stderr := captureOutput(t, func() { err = removeCard(client, "usg/17", 2) })
	if err == nil {
		t.Error("expected error")
	}
	if !strings.Contains(stderr, "Cannot remove 2× Card usg/17 (usg/17, common, $1.00) · only 1 in collection") {
		t.Errorf("stderr = %q", stderr)
	}
	if e := c2Entry(t, client, inventoryID(c.ID, FinishNonfoil, "en", "nm")); e.Count != 1 {
		t.Errorf("count changed to %d", e.Count)
	}
}

func TestRemoveCardUnknownCard(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	var err error
	_, stderr := captureOutput(t, func() { err = removeCard(client, "usg/999", 1) })
	if err == nil || !strings.Contains(stderr, "Cannot remove usg/999") {
		t.Errorf("err = %v, stderr = %q", err, stderr)
	}
}

func TestRemoveCardInvalidID(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	var err error
	captureOutput(t, func() { err = removeCard(client, "usg", 1) })
	if err == nil {
		t.Error("expected error for invalid card id")
	}
}

func TestRemoveCardsInteractive(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	count = 1
	a, b := testCard("usg", "1"), testCard("usg", "2")
	c2Own(t, client, a, FinishNonfoil, "en", "nm", 2)
	c2Own(t, client, b, FinishNonfoil, "en", "nm", 1)
	c2Stdin(t, "1\n 2 \n")

	captureOutput(t, func() { removeCardsInteractive(client, "usg") })

	if e := c2Entry(t, client, inventoryID(a.ID, FinishNonfoil, "en", "nm")); e.Count != 1 {
		t.Errorf("usg/1 count = %d, want 1", e.Count)
	}
	if _, err := client.getInventoryCollection().FindInventoryEntry(inventoryID(b.ID, FinishNonfoil, "en", "nm")); err == nil {
		t.Error("usg/2 should be gone (input is trimmed)")
	}
}

func TestRemoveCardsInteractiveNeedsSet(t *testing.T) {
	client := testDB(t)
	stderr := expectFatal(t, func() { removeCardsInteractive(client, "") })
	if !strings.Contains(stderr, "Interactive mode needs a set") {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestRemoveCardsPickerNothingToPick(t *testing.T) {
	client := testDB(t)
	c2ResetFlags(t)
	err := removeCardsPicker(client, "", 1)
	if err == nil || !strings.Contains(err.Error(), "no cards in your collection to pick from") {
		t.Errorf("err = %v", err)
	}
}
