package entities

import (
	"encoding/json"
	"testing"
)

func TestParseMultiDoc(t *testing.T) {
	in := `
apiVersion: backstage.io/v1alpha1
kind: Component
metadata:
  name: a
  annotations:
    released: 2024-01-31
---
---
apiVersion: backstage.io/v1alpha1
kind: System
metadata:
  name: b
`
	docs, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("got %d docs, want 2", len(docs))
	}
	if docs[0].Index != 1 || docs[1].Index != 3 {
		t.Errorf("indexes = %d, %d; want 1, 3", docs[0].Index, docs[1].Index)
	}
	if docs[1].Entity.Kind() != "System" || docs[1].Entity.Name() != "b" {
		t.Errorf("unexpected second entity: %v", docs[1].Entity)
	}

	b, err := json.Marshal(docs[0].Entity)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Metadata struct {
			Annotations map[string]any `json:"annotations"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(b, &got)
	if got.Metadata.Annotations["released"] != "2024-01-31" {
		t.Errorf("timestamp not kept as string: %v", got.Metadata.Annotations["released"])
	}
}

func TestParseErrors(t *testing.T) {
	if _, err := Parse([]byte("- a\n- b\n")); err == nil {
		t.Error("expected error for non-mapping document")
	}
	if _, err := Parse([]byte("a: [unclosed")); err == nil {
		t.Error("expected error for broken YAML")
	}
}
