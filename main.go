// backstage-validator validates Backstage catalog YAML files against the
// catalog backend (POST /api/catalog/validate-entity) before they are merged.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/alexflint/go-arg"

	"backstage-validator/internal/backstage"
	"backstage-validator/internal/discover"
	"backstage-validator/internal/dupes"
	"backstage-validator/internal/entities"
	"backstage-validator/internal/gitloc"
	"backstage-validator/internal/ignore"
	"backstage-validator/internal/logging"
)

// Exit codes.
const (
	exitOK      = 0 // everything is valid
	exitInvalid = 1 // at least one entity / file is invalid
	exitError   = 2 // usage error or Backstage could not be reached
)

// locator returns the Backstage location (always "url:<target>") for a file.
type locator func(file string) (string, error)

type args struct {
	Paths     []string      `arg:"positional,required" placeholder:"PATH" help:"files or directories to validate (directories are searched recursively for *.yaml and *.yml)"`
	URL       string        `arg:"--url,required,env:BACKSTAGE_URL" placeholder:"URL" help:"Backstage backend base URL, e.g. https://backstage.example.com"`
	Token     string        `arg:"--token,env:BACKSTAGE_TOKEN" placeholder:"TOKEN" help:"Bearer token for the Backstage API"`
	Location  string        `arg:"--location,env:BACKSTAGE_LOCATION" placeholder:"TEMPLATE" help:"url: location template, e.g. url:https://github.com/org/repo/blob/main/{path}, where {path} is the file path relative to the current directory; by default it is derived from the git origin remote and current branch/commit"`
	LogFormat string        `arg:"--log-format,env:LOG_FORMAT" default:"text" placeholder:"FORMAT" help:"log format: text or json"`
	LogLevel  string        `arg:"--log-level,env:LOG_LEVEL" default:"info" placeholder:"LEVEL" help:"log level: debug, info, warn or error"`
	Timeout   time.Duration `arg:"--timeout" default:"30s" help:"timeout of a single request to Backstage"`
	FailFast  bool          `arg:"--fail-fast" help:"stop at the first invalid entity"`

	NoDuplicateCheck bool `arg:"--no-duplicate-check" help:"do not report entities (kind, namespace, name) declared more than once across the validated files"`

	IgnoreFile string `arg:"--ignore-file,env:BV_IGNORE_FILE" placeholder:"FILE" help:"gitignore-style file with paths to skip; patterns are relative to the file's directory (default: .bvignore in the current directory, if it exists)"`
}

// version is set at build time: -ldflags "-X main.version=...".
var version = "dev"

func (args) Version() string {
	return "backstage-validator " + version
}

func (args) Description() string {
	return "Validates Backstage catalog entities (multi-document YAML supported) using the catalog backend's validate-entity endpoint.\n" +
		"Exit codes: 0 - all valid, 1 - validation errors found, 2 - usage or connection error."
}

func main() {
	var a args
	p := arg.MustParse(&a)

	log, err := logging.New(os.Stderr, a.LogFormat, a.LogLevel)
	if err != nil {
		p.Fail(err.Error())
	}
	loc, err := newLocator(a.Location)
	if err != nil {
		p.Fail(err.Error())
	}

	ignorePath, optional := a.IgnoreFile, false
	if ignorePath == "" {
		ignorePath, optional = ignore.DefaultFile, true
	}
	ign, err := ignore.Load(ignorePath, optional)
	if err != nil {
		p.Fail(err.Error())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	os.Exit(run(ctx, a, log, loc, ign))
}

// summary accumulates counters for the final report.
type summary struct {
	files, documents, valid, invalid, ignored, duplicates int

	dupes *dupes.Tracker // nil when the duplicate check is disabled
}

func run(ctx context.Context, a args, log *slog.Logger, loc locator, ign *ignore.Matcher) int {
	var s summary
	if !a.NoDuplicateCheck {
		s.dupes = dupes.New()
	}

	files, err := discover.Files(a.Paths, func(abs string, isDir bool) bool {
		if !ign.Ignored(abs, isDir) {
			return false
		}
		s.ignored++
		log.Debug("skipped by ignore file", "path", displayPath(abs), "dir", isDir)
		return true
	})
	if err != nil {
		log.Error("cannot collect files", "error", err)
		return exitError
	}
	if len(files) == 0 {
		if s.ignored > 0 {
			log.Info("nothing to validate: all paths are ignored", "ignored", s.ignored)
			return exitOK
		}
		log.Error("no YAML files found", "paths", a.Paths)
		return exitError
	}

	client := backstage.New(a.URL, a.Token, a.Timeout)

	for _, file := range files {
		s.files++
		fileLog := log.With("file", displayPath(file))

		code, stop := validateFile(ctx, client, a, fileLog, loc, file, &s)
		if code == exitError {
			return exitError
		}
		if stop {
			break
		}
	}

	for _, g := range s.dupes.Duplicates() {
		s.duplicates++
		places := make([]string, len(g.Sources))
		for i, src := range g.Sources {
			places[i] = src.String()
		}
		log.Error("duplicate entity", "entity", g.Ref, "count", len(g.Sources), "declared_in", places)
	}

	lvl := slog.LevelInfo
	if s.invalid > 0 || s.duplicates > 0 {
		lvl = slog.LevelError
	}
	log.Log(ctx, lvl, "validation finished",
		"files", s.files, "documents", s.documents, "valid", s.valid, "invalid", s.invalid,
		"duplicates", s.duplicates, "ignored", s.ignored)

	if s.invalid > 0 || s.duplicates > 0 {
		return exitInvalid
	}
	return exitOK
}

// validateFile validates every document of a file. It returns exitError if the
// whole run must be aborted, and stop=true when --fail-fast asks to stop.
func validateFile(ctx context.Context, client *backstage.Client, a args, log *slog.Logger, loc locator, file string, s *summary) (code int, stop bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		log.Error("cannot read file", "error", err)
		s.invalid++
		return exitInvalid, a.FailFast
	}

	docs, err := entities.Parse(data)
	if err != nil {
		log.Error("invalid YAML", "error", err)
		s.invalid++
		if a.FailFast {
			return exitInvalid, true
		}
	}
	if len(docs) == 0 && err == nil {
		log.Warn("no entities found in file")
		return exitOK, false
	}

	location, err := loc(file)
	if err != nil {
		log.Error("cannot determine location; pass --location explicitly", "error", err)
		return exitError, true
	}

	for _, doc := range docs {
		s.documents++
		if ref, ok := dupes.Ref(doc.Entity.Kind(), doc.Entity.Namespace(), doc.Entity.Name()); ok {
			s.dupes.Add(ref, dupes.Source{File: displayPath(file), Document: doc.Index})
		}
		docLog := log.With("document", doc.Index, "kind", doc.Entity.Kind(), "name", doc.Entity.Name(), "location", location)

		res, err := client.Validate(ctx, location, doc.Entity)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				docLog.Error("interrupted")
			} else {
				docLog.Error("validation request failed", "error", err)
			}
			return exitError, true
		}

		if res.Valid {
			s.valid++
			docLog.Info("entity is valid")
			continue
		}

		s.invalid++
		docLog.Error("entity is invalid", "problems", len(res.Problems))
		for i, p := range res.Problems {
			docLog.Error("validation problem", "problem", i+1, "error_name", p.Name, "error", p.Message)
		}
		if a.FailFast {
			return exitInvalid, true
		}
	}
	return exitOK, false
}

// newLocator returns the function that computes a file's location. With an
// empty template the location is derived from the git checkout the file is in.
func newLocator(tmpl string) (locator, error) {
	if tmpl == "" {
		return gitloc.NewResolver().Location, nil
	}
	if err := checkLocationTemplate(tmpl); err != nil {
		return nil, err
	}
	return func(file string) (string, error) { return buildLocation(tmpl, file), nil }, nil
}

// buildLocation expands the location template for a file.
func buildLocation(tmpl, file string) string {
	return strings.ReplaceAll(tmpl, "{path}", filepath.ToSlash(displayPath(file)))
}

// displayPath returns the path relative to the working directory when the file
// is inside it, and the absolute path otherwise.
func displayPath(file string) string {
	wd, err := os.Getwd()
	if err != nil {
		return file
	}
	rel, err := filepath.Rel(wd, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return file
	}
	return rel
}

// checkLocationTemplate makes sure the template is a url: location, the only
// type the validate-entity endpoint accepts.
func checkLocationTemplate(tmpl string) error {
	target, ok := strings.CutPrefix(tmpl, "url:")
	if !ok || target == "" {
		return fmt.Errorf("invalid --location %q: only 'url:<target>' is supported, e.g. %q",
			tmpl, "url:https://github.com/org/repo/blob/main/{path}")
	}
	return nil
}
