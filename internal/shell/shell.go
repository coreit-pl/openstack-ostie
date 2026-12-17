// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package shell generates the shell code used by an ostie session: the
// startup files of the session shell (bash or zsh) and the script that
// switches the context inside a running session.
package shell

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"

	"github.com/coreit-pl/openstack-ostie/internal/rc"
)

// Kind is a supported shell.
type Kind string

const (
	Bash Kind = "bash"
	Zsh  Kind = "zsh"
)

const (
	// EnvFile is the name of the context switch script in the session
	// directory; the session shell's ostie function sources and removes it.
	EnvFile = "env"

	bashrcFile = "bashrc"
	zshDir     = "zsh"

	passwordVar = "OS_PASSWORD"
)

var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

//go:embed templates/*.tmpl
var templateFS embed.FS

var templates = template.Must(template.New("").ParseFS(templateFS, "templates/*.tmpl"))

// DetectKind returns the kind of the shell at shellPath (typically $SHELL).
func DetectKind(shellPath string) (Kind, error) {
	base := filepath.Base(shellPath)
	switch {
	case shellPath == "":
		return "", fmt.Errorf("$SHELL is not set; ostie supports bash and zsh")
	case base == "bash" || strings.HasPrefix(base, "bash-"):
		return Bash, nil
	case base == "zsh" || strings.HasPrefix(base, "zsh-"):
		return Zsh, nil
	}
	return "", fmt.Errorf("unsupported shell %q; ostie supports bash and zsh", shellPath)
}

// Quote returns s as a single-quoted POSIX shell word.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Launch describes how to start the session shell.
type Launch struct {
	// Path is the shell executable.
	Path string
	// Args are the arguments, including argv[0].
	Args []string
	// Set lists environment variables to set, as KEY=VALUE.
	Set []string
	// Unset lists environment variables to remove.
	Unset []string
}

// Env applies the launch's changes to base (in os.Environ format) and
// returns the result.
func (l *Launch) Env(base []string) []string {
	drop := map[string]bool{}
	for _, k := range l.Unset {
		drop[k] = true
	}
	for _, kv := range l.Set {
		k, _, _ := strings.Cut(kv, "=")
		drop[k] = true
	}
	out := make([]string, 0, len(base)+len(l.Set))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			out = append(out, kv)
		}
	}
	return append(out, l.Set...)
}

// Options configures the startup files.
type Options struct {
	// Kind is the shell kind.
	Kind Kind
	// ShellPath is the shell executable to run.
	ShellPath string
	// SessionDir is the session directory; it must exist.
	SessionDir string
	// OstieBin is the absolute path of the ostie executable, called by the
	// session's ostie function.
	OstieBin string
	// Getenv looks up the environment ostie runs in; nil means os.LookupEnv.
	Getenv func(string) (string, bool)
}

type templateData struct {
	OstieBin string
}

// Prepare writes the startup files for the session shell into the session
// directory and returns how to launch the shell.
func Prepare(opts Options) (*Launch, error) {
	if opts.Getenv == nil {
		opts.Getenv = os.LookupEnv
	}
	if !filepath.IsAbs(opts.OstieBin) {
		return nil, fmt.Errorf("ostie executable path must be absolute: %q", opts.OstieBin)
	}
	data := templateData{OstieBin: Quote(opts.OstieBin)}

	// STARSHIP_SHELL inherited from the parent shell would make the startup
	// files believe starship manages the prompt even if the user's rc file
	// does not initialise it in this shell.
	unset := []string{"STARSHIP_SHELL"}

	switch opts.Kind {
	case Bash:
		rcPath := filepath.Join(opts.SessionDir, bashrcFile)
		if err := render("bashrc.tmpl", data, rcPath); err != nil {
			return nil, err
		}
		return &Launch{
			Path:  opts.ShellPath,
			Args:  []string{opts.ShellPath, "--rcfile", rcPath, "-i"},
			Unset: unset,
		}, nil

	case Zsh:
		dir := filepath.Join(opts.SessionDir, zshDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := render("zshenv.tmpl", data, filepath.Join(dir, ".zshenv")); err != nil {
			return nil, err
		}
		if err := render("zshrc.tmpl", data, filepath.Join(dir, ".zshrc")); err != nil {
			return nil, err
		}
		set := []string{"ZDOTDIR=" + dir}
		if orig, ok := opts.Getenv("ZDOTDIR"); ok && orig != "" {
			set = append(set, "OSTIE_ORIG_ZDOTDIR="+orig)
		} else {
			unset = append(unset, "OSTIE_ORIG_ZDOTDIR")
		}
		return &Launch{
			Path:  opts.ShellPath,
			Args:  []string{opts.ShellPath, "-i"},
			Set:   set,
			Unset: unset,
		}, nil
	}
	return nil, fmt.Errorf("unsupported shell kind %q", opts.Kind)
}

func render(name string, data templateData, dest string) error {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		return fmt.Errorf("render %s: %w", name, err)
	}
	return os.WriteFile(dest, buf.Bytes(), 0o600)
}

// SwitchScript returns the shell code that switches the session shell to a
// new context: it unsets every OS_* variable currently set in environ
// (os.Environ format) except OS_PASSWORD, exports the variables of the new
// context and updates OSTIE_CONTEXT and OSTIE_PREV_CONTEXT.
func SwitchScript(environ []string, env rc.Env, context, previous string) (string, error) {
	var unset []string
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OS_") && k != passwordVar && varName.MatchString(k) {
			unset = append(unset, k)
		}
	}
	sort.Strings(unset)

	var b strings.Builder
	b.WriteString("# Generated by ostie: context switch.\n")
	if len(unset) > 0 {
		b.WriteString("unset " + strings.Join(unset, " ") + "\n")
	}
	for _, k := range env.Keys() {
		if k == passwordVar {
			continue
		}
		if !varName.MatchString(k) {
			return "", fmt.Errorf("invalid variable name %q", k)
		}
		fmt.Fprintf(&b, "export %s=%s\n", k, Quote(env[k]))
	}
	fmt.Fprintf(&b, "export OSTIE_PREV_CONTEXT=%s\n", Quote(previous))
	fmt.Fprintf(&b, "export OSTIE_CONTEXT=%s\n", Quote(context))
	return b.String(), nil
}

// WriteSwitchScript writes script to the session directory atomically, so
// that the session shell never sources a partially written file.
func WriteSwitchScript(sessionDir, script string) error {
	tmp, err := os.CreateTemp(sessionDir, EnvFile+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.WriteString(script); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(sessionDir, EnvFile))
}
