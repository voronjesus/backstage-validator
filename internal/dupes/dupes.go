// Package dupes finds catalog entities that are declared more than once.
package dupes

import (
	"fmt"
	"strings"
)

// Source says where an entity was declared.
type Source struct {
	File     string
	Document int // 1-based position in a multi-document YAML file
}

func (s Source) String() string {
	return fmt.Sprintf("%s#%d", s.File, s.Document)
}

// Group is one entity reference declared in several places.
type Group struct {
	Ref     string
	Sources []Source
}

// Tracker collects entity references. A nil *Tracker accepts and ignores
// everything, which makes the check easy to switch off.
type Tracker struct {
	seen  map[string][]Source
	order []string
}

// New returns an empty Tracker.
func New() *Tracker {
	return &Tracker{seen: make(map[string][]Source)}
}

// Ref builds the canonical entity reference, "kind:namespace/name". Backstage
// compares all three parts case-insensitively and defaults the namespace to
// "default", so the same is done here. ok is false when kind or name is empty.
func Ref(kind, namespace, name string) (ref string, ok bool) {
	if kind == "" || name == "" {
		return "", false
	}
	if namespace == "" {
		namespace = "default"
	}
	return strings.ToLower(kind) + ":" + strings.ToLower(namespace) + "/" + strings.ToLower(name), true
}

// Add records a declaration of ref.
func (t *Tracker) Add(ref string, src Source) {
	if t == nil {
		return
	}
	if _, ok := t.seen[ref]; !ok {
		t.order = append(t.order, ref)
	}
	t.seen[ref] = append(t.seen[ref], src)
}

// Duplicates returns the references declared more than once, in the order in
// which they were first seen.
func (t *Tracker) Duplicates() []Group {
	if t == nil {
		return nil
	}
	var out []Group
	for _, ref := range t.order {
		if srcs := t.seen[ref]; len(srcs) > 1 {
			out = append(out, Group{Ref: ref, Sources: srcs})
		}
	}
	return out
}
