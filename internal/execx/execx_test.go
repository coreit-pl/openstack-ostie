// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package execx

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/session"
)

func loaded(t *testing.T, name, content string) *session.Loaded {
	t.Helper()
	p := filepath.Join(t.TempDir(), name+".rc")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := session.Load(config.Context{Name: name, Path: p})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestEnviron(t *testing.T) {
	l := loaded(t, "prod", "export OS_AUTH_URL=https://prod/v3\nexport OS_PASSWORD=from-file\n")
	base := []string{"PATH=/usr/bin", "OS_REGION_NAME=old", "OS_PASSWORD=old", "OSTIE_CONTEXT=dev", "OSTIE_SESSION_DIR=/s"}
	got := Environ(base, l, "pw")
	want := []string{"PATH=/usr/bin", "OSTIE_SESSION_DIR=/s", "OS_AUTH_URL=https://prod/v3", "OS_PASSWORD=pw", "OSTIE_CONTEXT=prod"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Environ = %v, want %v", got, want)
	}
}

type execCall struct {
	path      string
	argv, env []string
	nullStdin bool
}

func TestRunSingleContextExecs(t *testing.T) {
	var call *execCall
	r := &Runner{
		lookPath: func(file string) (string, error) { return "/usr/bin/" + file, nil },
		execve: func(path string, argv, env []string, nullStdin bool) error {
			call = &execCall{path, argv, env, nullStdin}
			return nil
		},
	}
	l := loaded(t, "prod", "export OS_AUTH_URL=https://prod/v3\n")
	var stderr bytes.Buffer
	code, err := r.Run(Options{
		Contexts:  []*session.Loaded{l},
		Command:   []string{"openstack", "server", "list"},
		Password:  "pw",
		NullStdin: true,
		Environ:   []string{"PATH=/usr/bin"},
		Stderr:    &stderr,
	})
	if err != nil || code != 0 {
		t.Fatalf("Run = %d, %v", code, err)
	}
	if call == nil || call.path != "/usr/bin/openstack" || !reflect.DeepEqual(call.argv, []string{"openstack", "server", "list"}) || !call.nullStdin {
		t.Fatalf("execve call = %+v", call)
	}
	if !reflect.DeepEqual(call.env, []string{"PATH=/usr/bin", "OS_AUTH_URL=https://prod/v3", "OS_PASSWORD=pw", "OSTIE_CONTEXT=prod"}) {
		t.Errorf("env = %v", call.env)
	}
	if stderr.Len() != 0 {
		t.Errorf("single context must not print a header: %q", stderr.String())
	}
}

func TestRunErrors(t *testing.T) {
	l := loaded(t, "prod", "")
	notFound := &Runner{
		lookPath: func(string) (string, error) { return "", errors.New("nope") },
		execve:   func(string, []string, []string, bool) error { t.Fatal("execve called"); return nil },
	}
	if code, err := notFound.Run(Options{Contexts: []*session.Loaded{l}, Command: []string{"nope"}}); code != 127 || err == nil || !strings.Contains(err.Error(), "command not found") {
		t.Errorf("not found: %d, %v", code, err)
	}

	failing := &Runner{
		lookPath: func(f string) (string, error) { return "/bin/" + f, nil },
		execve:   func(string, []string, []string, bool) error { return errors.New("permission denied") },
	}
	if code, err := failing.Run(Options{Contexts: []*session.Loaded{l}, Command: []string{"x"}}); code != 126 || err == nil {
		t.Errorf("exec failure: %d, %v", code, err)
	}

	if code, err := NewRunner().Run(Options{Command: []string{"true"}}); code != 1 || err == nil {
		t.Errorf("no contexts: %d, %v", code, err)
	}
	if code, err := NewRunner().Run(Options{Contexts: []*session.Loaded{l}}); code != 1 || err == nil {
		t.Errorf("no command: %d, %v", code, err)
	}
}

// threeContexts returns contexts a, b, c.
func threeContexts(t *testing.T) []*session.Loaded {
	return []*session.Loaded{
		loaded(t, "a", "export OS_AUTH_URL=https://a/v3\n"),
		loaded(t, "b", "export OS_AUTH_URL=https://b/v3\n"),
		loaded(t, "c", "export OS_AUTH_URL=https://c/v3\n"),
	}
}

func runMulti(t *testing.T, o Options) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	o.Stdout, o.Stderr = &stdout, &stderr
	if o.Environ == nil {
		o.Environ = []string{"PATH=" + os.Getenv("PATH"), "OS_TOKEN=leak"}
	}
	code, err := NewRunner().Run(o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return code, stdout.String(), stderr.String()
}

func TestRunMultipleContexts(t *testing.T) {
	code, out, errOut := runMulti(t, Options{
		Contexts: threeContexts(t),
		Command:  []string{"sh", "-c", `echo "$OSTIE_CONTEXT $OS_AUTH_URL $OS_PASSWORD ${OS_TOKEN-unset}"`},
		Password: "pw",
	})
	if code != 0 {
		t.Errorf("code = %d", code)
	}
	if want := "a https://a/v3 pw unset\nb https://b/v3 pw unset\nc https://c/v3 pw unset\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if want := "==> a\n==> b\n==> c\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}

func TestRunMultipleExitCodes(t *testing.T) {
	// a exits 3, b succeeds, c exits 5.
	script := `case "$OSTIE_CONTEXT" in a) exit 3;; c) exit 5;; esac; echo "$OSTIE_CONTEXT"`

	code, out, _ := runMulti(t, Options{Contexts: threeContexts(t), Command: []string{"sh", "-c", script}})
	if code != 5 || out != "b\n" {
		t.Errorf("all: code=%d out=%q, want 5 and b", code, out)
	}

	code, out, errOut := runMulti(t, Options{Contexts: threeContexts(t), Command: []string{"sh", "-c", script}, ExitEarly: true})
	if code != 3 || out != "" || errOut != "==> a\n" {
		t.Errorf("exit early: code=%d out=%q stderr=%q", code, out, errOut)
	}
}

func TestRunMultipleStdin(t *testing.T) {
	ctxs := threeContexts(t)[:2]
	code, out, _ := runMulti(t, Options{Contexts: ctxs, Command: []string{"cat"}, Stdin: strings.NewReader("data\n")})
	if code != 0 || out != "data\n" {
		t.Errorf("stdin passed: code=%d out=%q (first command consumes it)", code, out)
	}
	code, out, _ = runMulti(t, Options{Contexts: ctxs, Command: []string{"cat"}, Stdin: strings.NewReader("data\n"), NullStdin: true})
	if code != 0 || out != "" {
		t.Errorf("null stdin: code=%d out=%q", code, out)
	}
}

func TestRunMultipleKilledBySignal(t *testing.T) {
	code, _, _ := runMulti(t, Options{Contexts: threeContexts(t)[:2], Command: []string{"sh", "-c", "kill -TERM $$"}})
	if code != 128+15 {
		t.Errorf("code = %d, want %d", code, 128+15)
	}
}
