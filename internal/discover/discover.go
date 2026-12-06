// Package discover finds YAML files to validate.
package discover

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// skipDirs are directory names that are never descended into.
var skipDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	"vendor":       {},
	".idea":        {},
}

// IsYAML reports whether the file name has a YAML extension.
func IsYAML(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return true
	}
	return false
}

// Files expands the given paths into a sorted, de-duplicated list of absolute
// file paths. A file path is taken as is (whatever its extension); a directory
// is walked recursively and only *.yaml / *.yml files are returned.
//
// skip, when not nil, is asked about every candidate (explicit files, walked
// files and walked directories); a skipped directory is not descended into.
// It is never called for the root directories given in paths.
func Files(paths []string, skip func(abs string, isDir bool) bool) ([]string, error) {
	if skip == nil {
		skip = func(string, bool) bool { return false }
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}

	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("resolve %q: %w", p, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			if !skip(abs, false) {
				add(abs)
			}
			continue
		}
		err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path == abs {
					return nil
				}
				if _, builtin := skipDirs[d.Name()]; builtin || skip(path, true) {
					return filepath.SkipDir
				}
				return nil
			}
			if IsYAML(d.Name()) && !skip(path, false) {
				add(path)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk %q: %w", p, err)
		}
	}
	sort.Strings(out)
	return out, nil
}
