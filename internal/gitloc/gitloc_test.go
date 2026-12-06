package gitloc

import (
	"os"
	"path/filepath"
	"testing"
)

func makeRepo(t *testing.T, remote, head string) string {
	t.Helper()
	root := t.TempDir()
	git := filepath.Join(root, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = " + remote + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
	if err := os.WriteFile(filepath.Join(git, "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte(head+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "svc", "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLocation(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name, remote, head, want string
	}{
		{"github ssh", "git@github.com:org/repo.git", "ref: refs/heads/main",
			"url:https://github.com/org/repo/blob/main/svc/a/catalog-info.yaml"},
		{"https with credentials", "https://gitlab-ci-token:secret@gitlab.example.com/group/sub/repo.git", "ref: refs/heads/feature/x",
			"url:https://gitlab.example.com/group/sub/repo/-/blob/feature/x/svc/a/catalog-info.yaml"},
		{"ssh scheme with port", "ssh://git@git.example.com:2222/org/repo.git", "ref: refs/heads/main",
			"url:https://git.example.com/org/repo/blob/main/svc/a/catalog-info.yaml"},
		{"detached head", "https://github.com/org/repo", sha,
			"url:https://github.com/org/repo/blob/" + sha + "/svc/a/catalog-info.yaml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := makeRepo(t, tc.remote, tc.head)
			got, err := NewResolver().Location(filepath.Join(root, "svc", "a", "catalog-info.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestLocationErrors(t *testing.T) {
	if _, err := NewResolver().Location(filepath.Join(t.TempDir(), "x.yaml")); err == nil {
		t.Error("expected error outside of a git repository")
	}

	root := makeRepo(t, "git@github.com:org/repo.git", "ref: refs/heads/main")
	cfg := filepath.Join(root, ".git", "config")
	if err := os.WriteFile(cfg, []byte("[core]\n\tbare = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewResolver().Location(filepath.Join(root, "x.yaml")); err == nil {
		t.Error("expected error without origin remote")
	}
}
