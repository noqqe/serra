package serra

import (
	"reflect"
	"testing"
)

func TestSplitTypeLine(t *testing.T) {
	tests := []struct {
		in        string
		main, sub []string
	}{
		{"Instant", []string{"Instant"}, nil},
		{"Legendary Artifact Creature — Human Wizard", []string{"Artifact", "Creature"}, []string{"Human", "Wizard"}},
		{"Basic Land — Forest", []string{"Land"}, []string{"Forest"}},
		{"Legendary Planeswalker — Jace", []string{"Planeswalker"}, []string{"Jace"}},
		{"Tribal Instant — Elf", []string{"Instant"}, []string{"Elf"}},
		{"Creature — Human Wizard // Creature — Human Insect", []string{"Creature"}, []string{"Human", "Wizard", "Insect"}},
		{"Instant // Sorcery", []string{"Instant", "Sorcery"}, nil},
		{"Enchantment — Aura // Enchantment — Aura", []string{"Enchantment"}, []string{"Aura"}},
		{"Battle — Siege", nil, []string{"Siege"}},
		{"", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			main, sub := splitTypeLine(tt.in)
			if !reflect.DeepEqual(main, tt.main) || !reflect.DeepEqual(sub, tt.sub) {
				t.Errorf("splitTypeLine(%q) = (%#v, %#v), want (%#v, %#v)", tt.in, main, sub, tt.main, tt.sub)
			}
		})
	}
}
