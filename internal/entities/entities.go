// Package entities parses (multi-document) YAML into entity objects.
package entities

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// Entity is a single parsed YAML document, ready to be marshalled to JSON.
type Entity map[string]any

// Doc is one document of a YAML stream.
type Doc struct {
	// Index is the 1-based position of the document in the file.
	Index  int
	Entity Entity
}

// Kind returns metadata-independent kind of the entity, or "" if absent.
func (e Entity) Kind() string {
	s, _ := e["kind"].(string)
	return s
}

// Namespace returns metadata.namespace, or "" if absent.
func (e Entity) Namespace() string {
	md, _ := e["metadata"].(map[string]any)
	s, _ := md["namespace"].(string)
	return s
}

// Name returns metadata.name, or "" if absent.
func (e Entity) Name() string {
	md, _ := e["metadata"].(map[string]any)
	s, _ := md["name"].(string)
	return s
}

// Parse reads all YAML documents from data. Empty documents (for example a
// trailing "---") are skipped, but keep their position in Index numbering.
// Every non-empty document must be a mapping.
func Parse(data []byte) ([]Doc, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var docs []Doc

	for i := 1; ; i++ {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return docs, fmt.Errorf("document %d: %w", i, err)
		}
		if node.Kind == 0 {
			continue
		}
		stringifyTimestamps(&node)

		var v any
		if err := node.Decode(&v); err != nil {
			return docs, fmt.Errorf("document %d: %w", i, err)
		}
		switch m := v.(type) {
		case nil:
			continue
		case map[string]any:
			docs = append(docs, Doc{Index: i, Entity: Entity(m)})
		default:
			return docs, fmt.Errorf("document %d: expected a mapping at the top level, got %T", i, v)
		}
	}
}

// stringifyTimestamps makes sure unquoted values such as 2024-01-31 stay
// strings instead of being turned into time.Time (and thus a different JSON
// representation) when the document is decoded.
func stringifyTimestamps(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!timestamp" {
		n.Tag = "!!str"
	}
	for _, c := range n.Content {
		stringifyTimestamps(c)
	}
}
