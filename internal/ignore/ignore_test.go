package ignore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatcher(t *testing.T) {
	root := t.TempDir()
	m := FromLines(root,
		"# comment",
		"",
		"/.github/",
		"mkdocs.yml",
		"docs/**/*.yaml",
		"*.generated.yaml",
		"!keep.generated.yaml",
	)

	tests := []struct {
		rel   string
		isDir bool
		want  bool
	}{
		{".github", true, true},
		{".github/workflows/ci.yml", false, true}, // matched through its parent directory in a walk
		{"mkdocs.yml", false, true},
		{"sub/mkdocs.yml", false, true},
		{"docs/a/b/x.yaml", false, true},
		{"docs/x.yml", false, false},
		{"svc/a.generated.yaml", false, true},
		{"svc/keep.generated.yaml", false, false},
		{"svc/catalog-info.yaml", false, false},
	}
	for _, tc := range tests {
		got := m.Ignored(filepath.Join(root, filepath.FromSlash(tc.rel)), tc.isDir)
		if got != tc.want {
			t.Errorf("Ignored(%q, dir=%v) = %v, want %v", tc.rel, tc.isDir, got, tc.want)
		}
	}

	if m.Ignored(filepath.Join(filepath.Dir(root), "mkdocs.yml"), false) {
		t.Error("path outside of the ignore file's directory must not be ignored")
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()

	m, err := Load(filepath.Join(dir, "missing"), true)
	if err != nil || m != nil {
		t.Fatalf("optional missing file: m=%v err=%v", m, err)
	}
	if m.Ignored("/anything", false) {
		t.Error("nil matcher must ignore nothing")
	}
	if _, err := Load(filepath.Join(dir, "missing"), false); err == nil {
		t.Error("required missing file: expected error")
	}

	p := filepath.Join(dir, DefaultFile)
	if err := os.WriteFile(p, []byte("mkdocs.yml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err = Load(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Ignored(filepath.Join(dir, "mkdocs.yml"), false) {
		t.Error("mkdocs.yml should be ignored")
	}
}
