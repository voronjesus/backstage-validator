package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backstage-validator/internal/ignore"
	"backstage-validator/internal/logging"
)

const multiDoc = `apiVersion: backstage.io/v1alpha1
kind: Component
metadata:
  name: good
spec:
  type: service
---
apiVersion: backstage.io/v1alpha1
kind: Component
metadata:
  name: bad
spec:
  type: service
`

func TestRunMultiDocument(t *testing.T) {
	var (
		mu       sync.Mutex
		received []map[string]any
		auth     string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog/validate-entity" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("bad body: %v", err)
		}
		mu.Lock()
		received = append(received, req)
		auth = r.Header.Get("Authorization")
		mu.Unlock()

		entity := req["entity"].(map[string]any)
		if entity["metadata"].(map[string]any)["name"] == "bad" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":[{"name":"ValidationError","message":"spec.owner is missing"}]}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "catalog-info.yaml"), []byte(multiDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	log, err := logging.New(&logs, "json", "info")
	if err != nil {
		t.Fatal(err)
	}

	a := args{
		Paths:   []string{dir},
		URL:     srv.URL,
		Token:   "secret",
		Timeout: 5 * time.Second,
	}
	if code := run(context.Background(), a, log, testLocator, nil); code != exitInvalid {
		t.Fatalf("exit code = %d, want %d\nlogs:\n%s", code, exitInvalid, logs.String())
	}

	if len(received) != 2 {
		t.Fatalf("got %d requests, want 2", len(received))
	}
	if auth != "Bearer secret" {
		t.Errorf("Authorization = %q", auth)
	}
	loc := received[0]["location"].(string)
	if !strings.HasPrefix(loc, "url:https://git.example.com/org/repo/blob/main/") || !strings.HasSuffix(loc, "catalog-info.yaml") {
		t.Errorf("unexpected location %q", loc)
	}
	if !strings.Contains(logs.String(), "spec.owner is missing") {
		t.Errorf("problem not logged:\n%s", logs.String())
	}
}

func TestRunUnauthorizedAborts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(multiDoc), 0o644)
	log, _ := logging.New(io.Discard, "text", "info")

	code := run(context.Background(), args{Paths: []string{dir}, URL: srv.URL, Timeout: time.Second}, log, testLocator, nil)
	if code != exitError {
		t.Fatalf("exit code = %d, want %d", code, exitError)
	}
}

func TestRunLocationErrorAborts(t *testing.T) {
	dir := t.TempDir() // not a git repository
	_ = os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(multiDoc), 0o644)
	log, _ := logging.New(io.Discard, "text", "info")

	loc, err := newLocator("")
	if err != nil {
		t.Fatal(err)
	}
	code := run(context.Background(), args{Paths: []string{dir}, URL: "http://127.0.0.1:1", Timeout: time.Second}, log, loc, nil)
	if code != exitError {
		t.Fatalf("exit code = %d, want %d", code, exitError)
	}
}

func TestRunIgnore(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	good := "apiVersion: backstage.io/v1alpha1\nkind: Component\nmetadata:\n  name: x\n"
	for _, f := range []string{"catalog-info.yaml", "mkdocs.yml", "other/x.yaml"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(good), 0o644)
	}
	log, _ := logging.New(io.Discard, "text", "info")
	a := args{Paths: []string{dir}, URL: srv.URL, Timeout: time.Second}

	ign := ignore.FromLines(dir, "mkdocs.yml", "/other/")
	if code := run(context.Background(), a, log, testLocator, ign); code != exitOK {
		t.Fatalf("exit code = %d, want %d", code, exitOK)
	}
	if requests != 1 {
		t.Errorf("got %d requests, want 1 (only catalog-info.yaml)", requests)
	}

	// everything ignored: not an error
	requests = 0
	ign = ignore.FromLines(dir, "*.yaml", "*.yml")
	if code := run(context.Background(), a, log, testLocator, ign); code != exitOK || requests != 0 {
		t.Errorf("all ignored: code=%d requests=%d", code, requests)
	}
}

func TestRunDuplicates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK) // Backstage itself accepts every entity
	}))
	defer srv.Close()

	dir := t.TempDir()
	write := func(name, kind, entity string) {
		doc := "apiVersion: backstage.io/v1alpha1\nkind: " + kind + "\nmetadata:\n  name: " + entity + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.yaml", "Component", "svc")
	write("b.yaml", "component", "SVC")   // same entity: kind and name are case-insensitive
	write("c.yaml", "Resource", "svc")    // different kind: fine
	write("d.yaml", "Component", "other") // unique

	var logs bytes.Buffer
	log, _ := logging.New(&logs, "json", "info")
	a := args{Paths: []string{dir}, URL: srv.URL, Timeout: time.Second}

	if code := run(context.Background(), a, log, testLocator, nil); code != exitInvalid {
		t.Fatalf("exit code = %d, want %d\n%s", code, exitInvalid, logs.String())
	}
	out := logs.String()
	if !strings.Contains(out, `"duplicate entity"`) || !strings.Contains(out, "component:default/svc") {
		t.Errorf("duplicate not reported:\n%s", out)
	}
	if strings.Count(out, `"duplicate entity"`) != 1 {
		t.Errorf("expected exactly one duplicate group:\n%s", out)
	}

	a.NoDuplicateCheck = true
	if code := run(context.Background(), a, log, testLocator, nil); code != exitOK {
		t.Fatalf("with --no-duplicate-check exit code = %d, want %d", code, exitOK)
	}
}

func testLocator(file string) (string, error) {
	return "url:https://git.example.com/org/repo/blob/main/" + filepath.Base(file), nil
}

func TestBuildLocation(t *testing.T) {
	got := buildLocation("url:https://git.example.com/org/repo/blob/main/{path}", filepath.Join(mustWd(t), "svc", "catalog-info.yaml"))
	want := "url:https://git.example.com/org/repo/blob/main/svc/catalog-info.yaml"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCheckLocationTemplate(t *testing.T) {
	for _, ok := range []string{"url:https://x/{path}", "url:https://x"} {
		if err := checkLocationTemplate(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "nocolon", ":x", "url:", "file:/tmp/x.yaml", "file:{abs}", "/tmp/{path}"} {
		if err := checkLocationTemplate(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func mustWd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}
