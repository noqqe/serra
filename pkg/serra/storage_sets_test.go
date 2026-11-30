package serra

import "testing"

func TestGetSetByCode(t *testing.T) {
	list := SetList{Data: []Set{{Code: "usg", Name: "Urza's Saga"}, {Code: "mmq", Name: "Mercadian Masques"}}}

	got := list.GetSetByCode("mmq")
	if got == nil || got.Name != "Mercadian Masques" {
		t.Fatalf("GetSetByCode(mmq) = %+v", got)
	}
	if got != &list.Data[1] {
		t.Error("GetSetByCode should return a pointer into the list")
	}
	if got := list.GetSetByCode("USG"); got != nil {
		t.Errorf("lookup should be case sensitive, got %+v", got)
	}
	if got := list.GetSetByCode("xyz"); got != nil {
		t.Errorf("GetSetByCode(xyz) = %+v, want nil", got)
	}
	if got := (SetList{}).GetSetByCode("usg"); got != nil {
		t.Errorf("empty list returned %+v", got)
	}
}
