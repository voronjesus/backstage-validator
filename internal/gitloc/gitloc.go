// Package gitloc derives Backstage "url:" locations for files that live in a
// git checkout. It reads .git/config and .git/HEAD directly, so no git binary
// is needed (important for minimal container images).
package gitloc

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var sha1Re = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Resolver builds url: locations and caches per-repository lookups.
type Resolver struct {
	repos map[string]repoInfo
}

type repoInfo struct {
	prefix string // https://host/owner/repo/blob/<ref>/
}

// NewResolver returns an empty Resolver.
func NewResolver() *Resolver {
	return &Resolver{repos: make(map[string]repoInfo)}
}

// Location returns "url:https://host/owner/repo/blob/<ref>/<path in repo>" for
// the given absolute file path.
func (r *Resolver) Location(file string) (string, error) {
	root, err := findRoot(filepath.Dir(file))
	if err != nil {
		return "", err
	}
	info, ok := r.repos[root]
	if !ok {
		if info, err = load(root); err != nil {
			return "", err
		}
		r.repos[root] = info
	}
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return "", err
	}
	return "url:" + info.prefix + escapePath(filepath.ToSlash(rel)), nil
}

func findRoot(dir string) (string, error) {
	for {
		fi, err := os.Stat(filepath.Join(dir, ".git"))
		if err == nil {
			if !fi.IsDir() {
				return "", fmt.Errorf("%s: .git is a file (worktree or submodule), which is not supported", dir)
			}
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("file is not inside a git repository")
		}
		dir = parent
	}
}

func load(root string) (repoInfo, error) {
	remote, err := originURL(filepath.Join(root, ".git", "config"))
	if err != nil {
		return repoInfo{}, err
	}
	base, host, err := httpsBase(remote)
	if err != nil {
		return repoInfo{}, err
	}
	ref, err := headRef(filepath.Join(root, ".git", "HEAD"))
	if err != nil {
		return repoInfo{}, err
	}
	blob := "/blob/"
	if strings.Contains(strings.ToLower(host), "gitlab") {
		blob = "/-/blob/"
	}
	return repoInfo{prefix: base + blob + escapePath(ref) + "/"}, nil
}

// originURL extracts the url of the "origin" remote from a git config file.
func originURL(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	inOrigin := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "["):
			inOrigin = strings.EqualFold(strings.Join(strings.Fields(line), " "), `[remote "origin"]`)
		case inOrigin:
			if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "url" {
				return strings.TrimSpace(v), nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", errors.New(`remote "origin" is not configured in .git/config`)
}

// headRef returns the current branch name, or the commit SHA when HEAD is
// detached (the usual state in CI checkouts).
func headRef(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	head := strings.TrimSpace(string(b))
	if ref, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
		return ref, nil
	}
	if sha1Re.MatchString(head) {
		return head, nil
	}
	return "", fmt.Errorf("cannot determine current branch from HEAD %q", head)
}

// httpsBase converts a git remote (ssh, scp-like or http(s)) into
// https://host/owner/repo, dropping credentials and the .git suffix.
func httpsBase(remote string) (base, host string, err error) {
	var path string
	switch {
	case strings.Contains(remote, "://"):
		u, perr := url.Parse(remote)
		if perr != nil || u.Hostname() == "" {
			return "", "", fmt.Errorf("unsupported remote URL")
		}
		host, path = u.Hostname(), u.Path
		if u.Scheme == "http" || u.Scheme == "https" {
			host = u.Host // keep a non-default port
		}
	default: // scp-like: [user@]host:owner/repo.git
		h, p, ok := strings.Cut(remote, ":")
		if !ok || h == "" {
			return "", "", fmt.Errorf("unsupported remote URL")
		}
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, path = h, p
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" {
		return "", "", fmt.Errorf("unsupported remote URL")
	}
	return "https://" + host + "/" + path, host, nil
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}
