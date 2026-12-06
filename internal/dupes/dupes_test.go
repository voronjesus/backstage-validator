package dupes

import "testing"

func TestRef(t *testing.T) {
	got, ok := Ref("Component", "", "ArgoCD")
	if !ok || got != "component:default/argocd" {
		t.Errorf("got %q, %v", got, ok)
	}
	if got, _ := Ref("Component", "Prod", "x"); got != "component:prod/x" {
		t.Errorf("got %q", got)
	}
	if _, ok := Ref("", "", "x"); ok {
		t.Error("empty kind must not produce a ref")
	}
	if _, ok := Ref("Component", "", ""); ok {
		t.Error("empty name must not produce a ref")
	}
}

func TestTracker(t *testing.T) {
	tr := New()
	a, _ := Ref("Component", "", "a")
	b, _ := Ref("Resource", "", "a") // same name, different kind: not a duplicate
	tr.Add(a, Source{"one.yaml", 1})
	tr.Add(b, Source{"two.yaml", 1})
	tr.Add(a, Source{"three.yaml", 2})

	groups := tr.Duplicates()
	if len(groups) != 1 || groups[0].Ref != a || len(groups[0].Sources) != 2 {
		t.Fatalf("unexpected groups: %+v", groups)
	}
	if groups[0].Sources[1].String() != "three.yaml#2" {
		t.Errorf("source = %s", groups[0].Sources[1])
	}

	var nilTracker *Tracker
	nilTracker.Add(a, Source{"x", 1})
	if nilTracker.Duplicates() != nil {
		t.Error("nil tracker must report nothing")
	}
}
