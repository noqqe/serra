package serra

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chzyer/readline"
	"github.com/spf13/cobra"
)

func init() {
	removeCmd.Flags().Int64VarP(&count, "count", "c", 1, "Amount of cards to remove")
	removeCmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "Spin up interactive terminal")
	removeCmd.Flags().BoolVarP(&picker, "picker", "p", false, "Pick owned cards by name with a fuzzy finder (Tab selects multiple)")
	removeCmd.Flags().StringVarP(&set, "set", "s", "", "Filter by set code (usg/mmq/vow)")
	removeCmd.Flags().BoolVarP(&foil, "foil", "f", false, "Remove foil variant of card")
	removeCmd.Flags().BoolVarP(&etched, "etched", "", false, "Remove etched foil variant of card")
	removeCmd.Flags().StringVarP(&language, "language", "l", DefaultLanguage, "Language of the card (en, de, fr, ...)")
	removeCmd.Flags().StringVarP(&condition, "condition", "", DefaultCondition, "Condition of the card (nm, lp, mp, hp, dmg)")
	rootCmd.AddCommand(removeCmd)
}

var removeCmd = &cobra.Command{
	Aliases:       []string{"a"},
	Use:           "remove",
	Short:         "Remove a card from your collection",
	Long:          "Removes a card from your collection. Amount can be modified using flags",
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, cards []string) error {
		// One connection for all cards (and the whole interactive session)
		// instead of reconnecting per card.
		client := storageConnect()
		defer storageDisconnect(client)

		if picker {
			return removeCardsPicker(client, set, count)
		} else if interactive {
			removeCardsInteractive(client, set)
		} else {
			for _, card := range cards {
				removeCard(client, card, count)
			}
		}
		return nil
	},
}

// removeCardsPicker lets the user fuzzy-find owned card variants by name and
// removes --count copies of each selected one. The variant (finish, language,
// condition) comes from the picked entry, not from the flags.
func removeCardsPicker(client StorageClient, set string, count int64) error {
	entries, err := pickInventoryEntries(client, set)
	if err != nil {
		return err
	}
	for _, it := range entries {
		// removeCard reads the variant from these package-level flag vars.
		foil = it.Entry.Finish == FinishFoil
		etched = it.Entry.Finish == FinishEtched
		language = it.Entry.Language
		condition = it.Entry.Condition
		removeCard(client, fmt.Sprintf("%s/%s", it.Entry.Set, it.Entry.CollectorNumber), count)
	}
	return nil
}

func removeCardsInteractive(client StorageClient, set string) {
	l := Logger()

	if len(set) == 0 {
		l.Fatal("Option --set must be given in interactive mode")
	}

	rl, err := readline.New(fmt.Sprintf("%s> ", set))
	if err != nil {
		panic(err)
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err != nil { // io.EOF
			break
		}

		card := fmt.Sprintf("%s/%s", set, strings.TrimSpace(line))
		removeCard(client, card, count)
	}

}

func removeCard(client StorageClient, cardID string, count int64) error {
	cardsColl := client.getCardsCollection()
	invColl := client.getInventoryCollection()
	l := Logger()

	setName, collectorNumber, err := parseCardID(cardID)
	if err != nil {
		go playSoundNegative()
		return err
	}

	finish := FinishNonfoil
	if foil {
		finish = FinishFoil
	}
	if etched {
		finish = FinishEtched
	}

	card, err := cardsColl.FindCardByCollectorNumber(setName, collectorNumber)
	if err != nil {
		go playSoundNegative()
		l.Error(err)
		return err
	}

	id := inventoryID(card.ID, finish, language, condition)
	entry, err := invColl.FindInventoryEntry(id)
	if err != nil {
		go playSoundNegative()
		l.Errorf("No \"%s\" (%s, %s, %s) in the collection", card.Name, language, condition, finish)
		return errors.New("card variant not in collection")
	}

	if entry.Count < count {
		go playSoundNegative()
		l.Errorf("Only %d \"%s\" (%s, %s, %s) in the collection, cannot remove %d", entry.Count, card.Name, language, condition, finish, count)
		return errors.New("not enough copies in collection")
	}

	go playSoundPositive()
	remaining := entry.Count - count
	if remaining <= 0 {
		invColl.RemoveInventoryEntry(id)
		l.Infof("\"%s\" (%.2f%s%s) removed", card.Name, card.valueForFinish(finish), getCurrency(), finishSuffix(finish))
	} else {
		invColl.SetInventoryCount(id, remaining)
		l.Warnf("Reduced card amount of \"%s\" (%.2f%s%s) from %d to %d", card.Name, card.valueForFinish(finish), getCurrency(), finishSuffix(finish), entry.Count, remaining)
	}

	return nil
}
