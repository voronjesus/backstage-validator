package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFiles(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("a: 1"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := write("a.yaml")
	b := write("sub/b.YML")
	write("sub/readme.md")
	write(".git/ignored.yaml")
	write("node_modules/x/ignored.yaml")
	explicit := write("notes.txt")

	got, err := Files([]string{root, explicit, a}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{a: true, b: true, explicit: true}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, f := range got {
		if !want[f] {
			t.Errorf("unexpected file %s", f)
		}
	}

	if _, err := Files([]string{filepath.Join(root, "missing")}, nil); err == nil {
		t.Error("expected error for missing path")
	}

	// skip callback: an ignored file, an ignored directory and an ignored explicit file
	write("skipme/c.yaml")
	skip := func(p string, isDir bool) bool {
		return filepath.Base(p) == "skipme" || p == b || p == explicit
	}
	got, err = Files([]string{root, explicit}, skip)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != a {
		t.Fatalf("with skip: got %v, want only %s", got, a)
	}
}
