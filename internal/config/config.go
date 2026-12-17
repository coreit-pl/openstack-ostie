// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package config locates the configuration directory and discovers the
// contexts (RC files) in it, including the default context (default.rc).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/coreit-pl/openstack-ostie/internal/rc"
)

const (
	// DefaultFile is the file name of the default context.
	DefaultFile = "default.rc"
	// DefaultName is the context name of a regular default.rc file and the
	// alias that always refers to the default context.
	DefaultName = "default"

	rcSuffix     = ".rc"
	openrcSuffix = "-openrc.sh"
)

// validName restricts context names to characters that are safe in prompts,
// shell completion and file names. Names must not start with "-" (reserved
// for "ostie ctx -") or "." (hidden files).
var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@+-]*$`)

// Context is a single RC file.
type Context struct {
	// Name is the context name derived from the file name.
	Name string
	// Path is the path of the file in the configuration directory (symlinks
	// are not resolved).
	Path string
}

// Config is the result of scanning the configuration directory.
type Config struct {
	// Dir is the configuration directory.
	Dir string
	// Contexts are the discovered contexts, sorted by name.
	Contexts []Context
	// Default is the name of the default context, or "" if there is none.
	Default string
	// Warnings are non-fatal problems found while scanning.
	Warnings []string
}

// Dir returns the configuration directory:
// $OSTIE_DIR, else $XDG_CONFIG_HOME/openstack, else ~/.config/openstack.
func Dir() (string, error) {
	return dir(os.Getenv, os.UserHomeDir)
}

func dir(getenv func(string) string, home func() (string, error)) (string, error) {
	if d := getenv("OSTIE_DIR"); d != "" {
		return filepath.Abs(d)
	}
	// The XDG spec says relative paths must be ignored.
	if x := getenv("XDG_CONFIG_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "openstack"), nil
	}
	h, err := home()
	if err != nil {
		return "", fmt.Errorf("cannot determine configuration directory: %w", err)
	}
	return filepath.Join(h, ".config", "openstack"), nil
}

// contextName returns the context name for a file name, or "" if the file is
// not an RC file.
func contextName(fileName string) string {
	switch {
	case strings.HasSuffix(fileName, openrcSuffix):
		return strings.TrimSuffix(fileName, openrcSuffix)
	case strings.HasSuffix(fileName, rcSuffix):
		return strings.TrimSuffix(fileName, rcSuffix)
	}
	return ""
}

// Discover scans dir for contexts. A missing directory yields an empty
// Config, not an error.
func Discover(dir string) (*Config, error) {
	cfg := &Config{Dir: dir}

	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}

	byName := map[string]Context{}
	add := func(c Context) error {
		if prev, ok := byName[c.Name]; ok {
			return fmt.Errorf("context %q is defined by both %s and %s", c.Name, prev.Path, c.Path)
		}
		byName[c.Name] = c
		return nil
	}

	hasDefaultFile := false
	for _, e := range entries {
		fileName := e.Name()
		if fileName == DefaultFile {
			hasDefaultFile = true
			continue
		}
		if strings.HasPrefix(fileName, ".") {
			continue
		}
		name := contextName(fileName)
		if name == "" {
			continue
		}
		p := filepath.Join(dir, fileName)
		fi, err := os.Stat(p) // follows symlinks
		if err != nil {
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s: %v, skipped", p, err))
			continue
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		if !validName.MatchString(name) {
			cfg.Warnings = append(cfg.Warnings,
				fmt.Sprintf("%s: invalid context name %q (allowed: letters, digits, . _ @ + -), skipped", p, name))
			continue
		}
		if err := add(Context{Name: name, Path: p}); err != nil {
			return nil, err
		}
	}

	if hasDefaultFile {
		def, ctx, err := resolveDefault(dir, byName)
		if err != nil {
			return nil, err
		}
		if ctx != nil {
			if err := add(*ctx); err != nil {
				return nil, err
			}
		}
		cfg.Default = def
	}

	for _, c := range byName {
		cfg.Contexts = append(cfg.Contexts, c)
	}
	sort.Slice(cfg.Contexts, func(i, j int) bool { return cfg.Contexts[i].Name < cfg.Contexts[j].Name })

	cfg.Warnings = append(cfg.Warnings, usernameWarnings(cfg.Contexts)...)
	return cfg, nil
}

// resolveDefault interprets default.rc. It returns the default context name
// and, when default.rc is a context of its own, that context.
func resolveDefault(dir string, byName map[string]Context) (string, *Context, error) {
	p := filepath.Join(dir, DefaultFile)
	fi, err := os.Lstat(p)
	if err != nil {
		return "", nil, err
	}

	own := &Context{Name: DefaultName, Path: p}

	if fi.Mode()&fs.ModeSymlink == 0 {
		if !fi.Mode().IsRegular() {
			return "", nil, fmt.Errorf("%s is not a regular file", p)
		}
		return DefaultName, own, nil
	}

	target, err := os.Readlink(p)
	if err != nil {
		return "", nil, err
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", nil, fmt.Errorf("%s is a broken symlink (-> %s)", p, target)
	}
	st, err := os.Stat(resolved)
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s does not point to a regular file (-> %s)", p, target)
	}

	// Prefer the context the link names directly; this matters when several
	// contexts are symlinks to the same file.
	direct := target
	if !filepath.IsAbs(direct) {
		direct = filepath.Join(dir, direct)
	}
	direct = filepath.Clean(direct)
	for _, c := range byName {
		if filepath.Clean(c.Path) == direct {
			return c.Name, nil, nil
		}
	}

	// Otherwise compare fully resolved paths; pick the first name for stable
	// results.
	var matches []string
	for _, c := range byName {
		if r, err := filepath.EvalSymlinks(c.Path); err == nil && r == resolved {
			matches = append(matches, c.Name)
		}
	}
	if len(matches) > 0 {
		sort.Strings(matches)
		return matches[0], nil, nil
	}

	// A symlink to a file that is not a context: default.rc is its own context.
	return DefaultName, own, nil
}

// usernameWarnings reports when contexts use different OS_USERNAME values,
// because ostie uses one password for all of them. Files that fail to parse
// are skipped here; the error is reported when the context is loaded.
func usernameWarnings(contexts []Context) []string {
	users := map[string][]string{}
	for _, c := range contexts {
		res, err := rc.ParseFile(c.Path)
		if err != nil {
			continue
		}
		if u := res.Env["OS_USERNAME"]; u != "" {
			users[u] = append(users[u], c.Name)
		}
	}
	if len(users) < 2 {
		return nil
	}

	names := make([]string, 0, len(users))
	for u := range users {
		names = append(names, u)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, u := range names {
		parts = append(parts, fmt.Sprintf("%s (%s)", u, strings.Join(users[u], ", ")))
	}
	return []string{fmt.Sprintf(
		"contexts use different OS_USERNAME values: %s; the shared password will probably not work for all of them",
		strings.Join(parts, "; "))}
}

// Names returns the context names in sorted order.
func (c *Config) Names() []string {
	names := make([]string, len(c.Contexts))
	for i, ctx := range c.Contexts {
		names[i] = ctx.Name
	}
	return names
}

// Lookup returns the context with the given name. The name "default" also
// refers to the default context when default.rc is a symlink.
func (c *Config) Lookup(name string) (Context, bool) {
	for _, ctx := range c.Contexts {
		if ctx.Name == name {
			return ctx, true
		}
	}
	if name == DefaultName && c.Default != "" && c.Default != DefaultName {
		return c.Lookup(c.Default)
	}
	return Context{}, false
}

// UnknownContextError is returned for a context name that does not exist.
type UnknownContextError struct {
	Name      string
	Available []string
}

func (e *UnknownContextError) Error() string {
	if len(e.Available) == 0 {
		return fmt.Sprintf("unknown context %q (no contexts available)", e.Name)
	}
	return fmt.Sprintf("unknown context %q (available: %s)", e.Name, strings.Join(e.Available, ", "))
}

// Get is like Lookup but returns an *UnknownContextError if the context does
// not exist.
func (c *Config) Get(name string) (Context, error) {
	if ctx, ok := c.Lookup(name); ok {
		return ctx, nil
	}
	return Context{}, &UnknownContextError{Name: name, Available: c.Names()}
}

// Match returns the contexts matching any of the given names or glob
// patterns (path.Match syntax), de-duplicated and sorted by name. Every
// pattern must match at least one context.
func (c *Config) Match(patterns []string) ([]Context, error) {
	seen := map[string]Context{}
	for _, pat := range patterns {
		if _, err := path.Match(pat, ""); err != nil {
			return nil, fmt.Errorf("invalid pattern %q: %w", pat, err)
		}
		matched := false
		if ctx, ok := c.Lookup(pat); ok {
			seen[ctx.Name] = ctx
			matched = true
		}
		for _, ctx := range c.Contexts {
			if ok, _ := path.Match(pat, ctx.Name); ok {
				seen[ctx.Name] = ctx
				matched = true
			}
		}
		if !matched {
			return nil, fmt.Errorf("no context matches %q", pat)
		}
	}

	out := make([]Context, 0, len(seen))
	for _, ctx := range seen {
		out = append(out, ctx)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
