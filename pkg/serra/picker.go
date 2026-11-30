package serra

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ktr0731/go-fuzzyfinder"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// pickerProjection is the handful of card fields the fuzzy picker shows.
// Without it, picking from the whole "cards" collection (every printing
// Scryfall knows, after 'serra update') would load full documents including
// their price history.
var pickerProjection = bson.D{
	{"_id", 1},
	{"name", 1},
	{"set", 1},
	{"setname", 1},
	{"collectornumber", 1},
	{"rarity", 1},
	{"typeline", 1},
	{"manacost", 1},
	{"prices", 1},
}

// findCardsForPicker returns the cards matching filter with only
// pickerProjection's fields populated.
func (coll CardsCollection) findCardsForPicker(filter bson.D) ([]Card, error) {
	return coll.findCards(filter, options.Find().SetProjection(pickerProjection))
}

// cardPreview renders the preview pane shown next to the picker list.
func cardPreview(card Card, finish string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n", card.Name, card.ManaCost)
	fmt.Fprintf(&b, "Set:     %s (%s)\n", card.SetName, card.Set)
	fmt.Fprintf(&b, "Number:  %s\n", card.CollectorNumber)
	fmt.Fprintf(&b, "Rarity:  %s\n", card.Rarity)
	fmt.Fprintf(&b, "Type:    %s\n", card.TypeLine)
	fmt.Fprintf(&b, "Value:   %.2f%s%s\n", card.valueForFinish(finish), getCurrency(), finishSuffix(finish))
	return b.String()
}

// pickCards opens a fuzzy finder over every cached card (optionally limited
// to one set) and returns the cards the user selected. Tab selects multiple
// cards. Aborting the picker (Esc/Ctrl-C) returns no cards and no error.
func pickCards(client StorageClient, set, finish string) ([]Card, error) {
	filter := bson.D{}
	if set != "" {
		filter = bson.D{{"set", set}}
	}

	cards, err := client.getCardsCollection().findCardsForPicker(filter)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return nil, errors.New("no cards found to pick from, run 'serra update' first or check --set")
	}

	sort.Slice(cards, func(i, j int) bool {
		if cards[i].Name != cards[j].Name {
			return cards[i].Name < cards[j].Name
		}
		if cards[i].Set != cards[j].Set {
			return cards[i].Set < cards[j].Set
		}
		return cards[i].CollectorNumber < cards[j].CollectorNumber
	})

	idx, err := fuzzyfinder.FindMulti(
		cards,
		func(i int) string {
			c := cards[i]
			return fmt.Sprintf("%s (%s/%s, %s)", c.Name, c.Set, c.CollectorNumber, c.Rarity)
		},
		fuzzyfinder.WithPromptString("add> "),
		fuzzyfinder.WithHeader("Tab: select multiple, Enter: add, Esc: cancel"),
		fuzzyfinder.WithPreviewWindow(func(i, _, _ int) string {
			if i < 0 {
				return ""
			}
			return cardPreview(cards[i], finish)
		}),
	)
	if errors.Is(err, fuzzyfinder.ErrAbort) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	picked := make([]Card, 0, len(idx))
	for _, i := range idx {
		picked = append(picked, cards[i])
	}
	return picked, nil
}

// pickedInventoryEntry is an owned variant offered by the remove picker.
type pickedInventoryEntry struct {
	Entry InventoryEntry
	Card  Card
}

// pickInventoryEntries opens a fuzzy finder over every owned variant
// (card + finish + language + condition), optionally limited to one set, and
// returns the entries the user selected. Aborting returns nothing and no
// error.
func pickInventoryEntries(client StorageClient, set string) ([]pickedInventoryEntry, error) {
	filter := bson.D{}
	if set != "" {
		filter = bson.D{{"set", set}}
	}

	entries, err := client.getInventoryCollection().FindInventoryEntriesWithoutHistory(filter)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("no cards in your collection to pick from")
	}

	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.CardID)
	}
	cards, err := client.getCardsCollection().findCardsForPicker(bson.D{{"_id", bson.D{{"$in", ids}}}})
	if err != nil {
		return nil, err
	}
	cardsByID := make(map[string]Card, len(cards))
	for _, c := range cards {
		cardsByID[c.ID] = c
	}

	items := make([]pickedInventoryEntry, 0, len(entries))
	for _, e := range entries {
		card, ok := cardsByID[e.CardID]
		if !ok {
			// Inventory entry without cached Scryfall data - nothing
			// meaningful to show, and removeCard couldn't resolve it either.
			continue
		}
		items = append(items, pickedInventoryEntry{Entry: e, Card: card})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Card.Name != items[j].Card.Name {
			return items[i].Card.Name < items[j].Card.Name
		}
		return items[i].Entry.ID < items[j].Entry.ID
	})

	idx, err := fuzzyfinder.FindMulti(
		items,
		func(i int) string {
			it := items[i]
			return fmt.Sprintf("%dx %s (%s/%s, %s, %s, %s)", it.Entry.Count, it.Card.Name, it.Entry.Set, it.Entry.CollectorNumber, it.Entry.Finish, it.Entry.Language, it.Entry.Condition)
		},
		fuzzyfinder.WithPromptString("remove> "),
		fuzzyfinder.WithHeader("Tab: select multiple, Enter: remove, Esc: cancel"),
		fuzzyfinder.WithPreviewWindow(func(i, _, _ int) string {
			if i < 0 {
				return ""
			}
			it := items[i]
			return fmt.Sprintf("%s\nOwned:   %dx (%s, %s, %s)", cardPreview(it.Card, it.Entry.Finish), it.Entry.Count, it.Entry.Finish, it.Entry.Language, it.Entry.Condition)
		}),
	)
	if errors.Is(err, fuzzyfinder.ErrAbort) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	picked := make([]pickedInventoryEntry, 0, len(idx))
	for _, i := range idx {
		picked = append(picked, items[i])
	}
	return picked, nil
}
