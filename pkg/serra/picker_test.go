package serra

import "testing"

func TestCardPreview(t *testing.T) {
	c := testCard("usg", "17")
	c.Name = "Llanowar Elves"
	c.ManaCost = "{G}"
	c.SetName = "Urza's Saga"
	c.TypeLine = "Creature — Elf Druid"

	tests := []struct {
		cur, finish, value string
	}{
		{"USD", FinishNonfoil, "$1.00"},
		{"USD", FinishFoil, "$2.00, foil"},
		{"USD", FinishEtched, "$3.00, etched"},
		{"EUR", FinishFoil, "€1.50, foil"},
	}
	for _, tt := range tests {
		t.Run(tt.cur+"/"+tt.finish, func(t *testing.T) {
			t.Setenv("SERRA_CURRENCY", tt.cur)
			want := "Llanowar Elves {G}\n\n" +
				"Set:     Urza's Saga (usg)\n" +
				"Number:  17\n" +
				"Rarity:  common\n" +
				"Type:    Creature — Elf Druid\n" +
				"Value:   " + tt.value + "\n"
			if got := cardPreview(c, tt.finish); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
