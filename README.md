# backstage-validator

CLI for validating Backstage entities (`catalog-info.yaml` and the like) via the
`POST /api/catalog/validate-entity` endpoint, before the files reach the catalog.

## Build

```sh
go build -o backstage-validator .
```

### Docker

Release images are published to GHCR (`linux/amd64`, `linux/arm64`):

```sh
docker run --rm -v "$PWD:/work" \
  -e BACKSTAGE_URL -e BACKSTAGE_TOKEN \
  ghcr.io/<owner>/backstage-validator:latest .
```

The working directory in the image is `/work`. To build locally: `docker build -t backstage-validator .`

## Usage

```sh
export BACKSTAGE_URL=https://backstage.example.com
export BACKSTAGE_TOKEN=...

backstage-validator ./services                 # directory: recursively *.yaml / *.yml
backstage-validator catalog-info.yaml          # single file
backstage-validator --log-format json ./       # JSON logs (default: text)
```

A single YAML file may contain multiple documents (`---`): each document is
converted to JSON and sent as a separate request.

| Flag | Env | Default | Description |
|---|---|---|---|
| `--url` | `BACKSTAGE_URL` | — | Backstage backend base URL |
| `--token` | `BACKSTAGE_TOKEN` | — | Bearer token |
| `--location` | `BACKSTAGE_LOCATION` | derived from git | `url:` location template, see below |
| `--log-format` | `LOG_FORMAT` | `text` | `text` or `json` |
| `--log-level` | `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `--timeout` | — | `30s` | timeout of a single request |
| `--fail-fast` | — | `false` | stop at the first invalid entity |
| `--no-duplicate-check` | — | `false` | do not report entities declared more than once, see below |
| `--ignore-file` | `BV_IGNORE_FILE` | `.bvignore` (optional) | gitignore-style list of paths to skip, see below |

By default the validator does not stop at the first validation error: it checks
everything and reports a summary at the end.

### location

The `validate-entity` endpoint only accepts `url:<target>` locations
(`file:` is rejected with `only 'url:<target>' is supported`).

By default the location is derived from the git checkout the file lives in
(read directly from `.git/config` and `.git/HEAD`, no `git` binary needed):
`url:https://<host>/<owner>/<repo>/blob/<branch-or-commit>/<path in repo>`.
`git@host:...` and `ssh://` remotes are converted to `https://`, credentials are
stripped, GitLab hosts get `/-/blob/`. In CI (detached HEAD) the commit SHA is used
instead of a branch. When running in Docker, mount the repository root so that
`.git` is visible. Worktrees and submodules (where `.git` is a file) are not
supported — use `--location` there.

To override, pass a template. `{path}` is the file path relative to the current
directory. Example for CI:

```sh
backstage-validator \
  --location 'url:https://github.com/org/repo/blob/main/{path}' .
```

### Ignoring files (`.bvignore`)

Put a `.bvignore` file in the directory you run the validator from (the repository
root, and `/work` in Docker) to skip files that are not Backstage entities. The syntax
is the same as `.gitignore`: globs (`*`, `?`, `**`), a leading `/` anchors a pattern to
the file's directory, a trailing `/` matches directories only, `!` re-includes, `#`
starts a comment.

```gitignore
# not Backstage entities
mkdocs.yml
/.github/
**/*.generated.yaml
!keep.generated.yaml
```

Patterns apply to directories that are walked **and** to files passed explicitly
(handy with pre-commit). Use `--ignore-file PATH` (or `BV_IGNORE_FILE`) to point
to another file; then it must exist. Skipped paths are logged at `debug` level and
counted as `ignored` in the final summary. If every path is ignored, the run
succeeds.

### Duplicate check

Backstage validates entities one by one, so it cannot notice that two files
declare the same entity. The validator therefore also checks locally that every
`kind:namespace/name` is declared only once across all validated files (and
documents). Comparison is case-insensitive and the namespace defaults to
`default`, as in Backstage. Every duplicate is reported as an error listing all
places (`file#document`) and makes the exit code `1`:

```
level=ERROR msg="duplicate entity" entity=component:default/my-service count=2 declared_in="[a.yaml#1 b.yaml#1]"
```

Only the files that are actually validated are compared, so a partial run (for
example pre-commit with just the changed files) only finds duplicates within
that set. Disable the check with `--no-duplicate-check`.

### Exit codes

`0` — everything is valid, `1` — validation errors found (broken YAML or
duplicate entities included),
`2` — usage error, or Backstage is unreachable / rejected the token (the run is
aborted immediately).
Logs are written to stderr.
