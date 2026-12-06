// Package ignore implements .bvignore: a .gitignore-style list of paths that
// must not be validated.
package ignore

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
)

// DefaultFile is looked up in the current directory when --ignore-file is not set.
const DefaultFile = ".bvignore"

// Matcher reports whether a path is excluded. The zero value and a nil
// *Matcher exclude nothing.
type Matcher struct {
	root string
	gi   *gitignore.GitIgnore
}

// Load reads an ignore file. Patterns are matched relative to the directory
// that contains the file, exactly as .gitignore does. If the file does not
// exist, Load returns a nil Matcher and a nil error when optional is true.
func Load(path string, optional bool) (*Matcher, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	gi, err := gitignore.CompileIgnoreFile(abs)
	if err != nil {
		if optional && errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read ignore file: %w", err)
	}
	return &Matcher{root: filepath.Dir(abs), gi: gi}, nil
}

// FromLines builds a Matcher from in-memory patterns, relative to root.
func FromLines(root string, lines ...string) *Matcher {
	return &Matcher{root: root, gi: gitignore.CompileIgnoreLines(lines...)}
}

// Ignored reports whether the absolute path matches an ignore pattern.
// Paths outside the ignore file's directory are never ignored.
func (m *Matcher) Ignored(abs string, isDir bool) bool {
	if m == nil || m.gi == nil {
		return false
	}
	rel, err := filepath.Rel(m.root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	rel = filepath.ToSlash(rel)
	if isDir {
		rel += "/"
	}
	return m.gi.MatchesPath(rel)
}
