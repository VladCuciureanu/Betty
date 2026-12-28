package ops

import "testing"

func TestEveryOperationIsComplete(t *testing.T) {
	seen := map[string]bool{}
	for i := range Table {
		op := &Table[i]
		if seen[op.Name] {
			t.Errorf("%s appears twice", op.Name)
		}
		seen[op.Name] = true
		if op.Run == nil || op.Summary == "" {
			t.Errorf("%s lacks a use case or a summary", op.Name)
		}
		var a Args
		for _, p := range op.Params {
			a.Set(p.Name, "x") // panics on a parameter Args lacks
			if p.Usage == "" {
				t.Errorf("%s: parameter %s has no usage", op.Name, p.Name)
			}
		}
		if missing := op.Required(a); len(missing) != 0 {
			t.Errorf("%s still needs %v with every parameter set", op.Name, missing)
		}
	}
}

func TestGetAllNeedsOnlyAProperty(t *testing.T) {
	get := Find("get")
	a := Args{All: true}
	if got := get.Needs(a); len(got) != 1 || got[0] != "property" {
		t.Fatalf("needs=%v", got)
	}
	if a.Device = "kb"; get.Device(a) != "" {
		t.Fatal("get --all queued on a device")
	}
}
