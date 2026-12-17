// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/session"
	"github.com/coreit-pl/openstack-ostie/internal/shell"
)

const shellPID = 4242

type harness struct {
	t      *testing.T
	app    *App
	dir    string // configuration directory
	home   string
	env    map[string]string
	ppid   int
	stdout bytes.Buffer
	stderr bytes.Buffer

	prompts  []string // users passed to PromptPassword
	password string
	promptFn func(string) (string, error)

	picks  int
	pickFn func(*config.Config, string) (config.Context, error)

	runs     []session.RunOptions
	runCode  int
	runError error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		t:        t,
		dir:      t.TempDir(),
		home:     t.TempDir(),
		env:      map[string]string{"SHELL": "/bin/bash", "PATH": "/usr/bin"},
		ppid:     1,
		password: "secret",
	}
	h.app = &App{
		Stdin:     strings.NewReader(""),
		Stdout:    &h.stdout,
		Stderr:    &h.stderr,
		Getenv:    func(k string) string { return h.env[k] },
		Environ:   h.environ,
		Getppid:   func() int { return h.ppid },
		ConfigDir: func() (string, error) { return h.dir, nil },
		HomeDir:   func() (string, error) { return h.home, nil },
		Executable: func() (string, error) {
			return "/opt/ostie/bin/ostie", nil
		},
		PromptPassword: func(user string) (string, error) {
			h.prompts = append(h.prompts, user)
			if h.promptFn != nil {
				return h.promptFn(user)
			}
			return h.password, nil
		},
		Pick: func(cfg *config.Config, current string) (config.Context, error) {
			h.picks++
			if h.pickFn != nil {
				return h.pickFn(cfg, current)
			}
			return config.Context{}, errors.New("unexpected pick")
		},
		RunSession: func(o session.RunOptions) (int, error) {
			h.runs = append(h.runs, o)
			return h.runCode, h.runError
		},
	}
	return h
}

func (h *harness) environ() []string {
	var out []string
	for k, v := range h.env {
		out = append(out, k+"="+v)
	}
	return out
}

func (h *harness) rc(name, content string) string {
	h.t.Helper()
	p := filepath.Join(h.dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *harness) standardContexts() {
	h.rc("prod.rc", "export OS_AUTH_URL=https://prod/v3\nexport OS_USERNAME=jan\nexport OS_REGION_NAME=waw\n")
	h.rc("dev.rc", "export OS_AUTH_URL=https://dev/v3\nexport OS_USERNAME=jan\n")
}

func (h *harness) setDefault(target string) {
	h.t.Helper()
	if err := os.Symlink(target, filepath.Join(h.dir, config.DefaultFile)); err != nil {
		h.t.Fatal(err)
	}
}

// enterSession simulates running inside a session; direct means invoked by
// the session shell itself.
func (h *harness) enterSession(context, previous string, direct bool) string {
	h.t.Helper()
	sd := h.t.TempDir()
	h.env[session.EnvSessionDir] = sd
	h.env[session.EnvShellPID] = "4242"
	h.env[session.EnvContext] = context
	h.env[session.EnvPrevContext] = previous
	h.env[session.EnvPassword] = "session-pw"
	if direct {
		h.ppid = shellPID
	} else {
		h.ppid = 999
	}
	return sd
}

func (h *harness) run(args ...string) int {
	h.t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	return h.app.Run(args)
}

func (h *harness) expectCode(want int, args ...string) {
	h.t.Helper()
	if got := h.run(args...); got != want {
		h.t.Fatalf("ostie %v: exit code %d, want %d\nstdout: %s\nstderr: %s", args, got, want, h.stdout.String(), h.stderr.String())
	}
}

func TestVersion(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"version"}, {"--version"}} {
		h.expectCode(0, args...)
		out := h.stdout.String()
		if !strings.HasPrefix(out, "ostie ") || !strings.Contains(out, "GPL-3.0-or-later") || !strings.Contains(out, "NO WARRANTY") {
			t.Errorf("%v output: %q", args, out)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"bogus"},
		{"--bogus"},
		{"ctx", "a", "b"},
		{"current", "x"},
		{"info", "a", "b"},
		{"info", "--bogus"},
		{"completion"},
		{"completion", "fish"},
	} {
		h.expectCode(2, args...)
		if !strings.Contains(h.stderr.String(), "ostie --help") {
			t.Errorf("%v: stderr %q", args, h.stderr.String())
		}
	}
}

func TestCompletion(t *testing.T) {
	h := newHarness(t)
	for _, sh := range []string{"bash", "zsh"} {
		h.expectCode(0, "completion", sh)
		if !strings.Contains(h.stdout.String(), "ostie") {
			t.Errorf("%s completion output lacks ostie", sh)
		}
	}
}

func TestDynamicCompletion(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.expectCode(0, "__complete", "ctx", "")
	out := h.stdout.String()
	if !strings.Contains(out, "dev\n") || !strings.Contains(out, "prod\n") || strings.Contains(out, "-\n") {
		t.Errorf("completion outside session: %q", out)
	}

	h.enterSession("prod", "dev", true)
	h.expectCode(0, "__complete", "ctx", "")
	if !strings.Contains(h.stdout.String(), "-\n") {
		t.Errorf("completion should offer - in a session with a previous context: %q", h.stdout.String())
	}

	h.expectCode(0, "__complete", "info", "")
	if strings.Contains(h.stdout.String(), "-\n") {
		t.Errorf("info completion should not offer -: %q", h.stdout.String())
	}
}

func TestCurrent(t *testing.T) {
	h := newHarness(t)
	h.expectCode(1, "current")
	if h.stdout.Len() != 0 || h.stderr.Len() != 0 {
		t.Errorf("current outside a session printed %q / %q", h.stdout.String(), h.stderr.String())
	}

	h.enterSession("prod", "", false)
	h.expectCode(0, "current")
	if h.stdout.String() != "prod\n" {
		t.Errorf("current = %q", h.stdout.String())
	}
}

func TestInfoByName(t *testing.T) {
	h := newHarness(t)
	h.dir = filepath.Join(h.home, ".config", "openstack")
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h.standardContexts()

	h.expectCode(0, "info", "prod")
	out := h.stdout.String()
	for _, part := range []string{
		"Context:   prod\n",
		"File:      ~/.config/openstack/prod.rc\n",
		"Auth URL:  https://prod/v3\n",
		"Region:    waw\n",
		"Password:  not set\n",
	} {
		if !strings.Contains(out, part) {
			t.Errorf("info lacks %q:\n%s", part, out)
		}
	}

	h.expectCode(0, "info", "prod", "--json")
	var got map[string]any
	if err := json.Unmarshal(h.stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, h.stdout.String())
	}
	if got["context"] != "prod" || got["OS_REGION_NAME"] != "waw" || got["password_set"] != false {
		t.Errorf("JSON = %v", got)
	}

	h.expectCode(1, "info", "nope")
	if !strings.Contains(h.stderr.String(), `unknown context "nope" (available: dev, prod)`) {
		t.Errorf("stderr = %q", h.stderr.String())
	}

	h.enterSession("dev", "", false)
	h.expectCode(0, "info", "prod")
	if !strings.Contains(h.stdout.String(), "Password:  set\n") {
		t.Errorf("info <name> in a session should report the password as set:\n%s", h.stdout.String())
	}
}

func TestInfoCurrent(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()

	h.expectCode(1, "info")
	if !strings.Contains(h.stderr.String(), "not in an ostie session") {
		t.Errorf("stderr = %q", h.stderr.String())
	}

	sd := h.enterSession("prod", "", true)
	h.env["OS_AUTH_URL"] = "https://from-env/v3"
	h.env["OS_REGION_NAME"] = "env-region"
	l, err := session.Load(config.Context{Name: "prod", Path: filepath.Join(h.dir, "prod.rc")})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.WriteState(sd, l.State()); err != nil {
		t.Fatal(err)
	}

	h.expectCode(0, "info")
	out := h.stdout.String()
	for _, part := range []string{"Context:   prod\n", "Auth URL:  https://from-env/v3\n", "Region:    env-region\n", "Password:  set\n", "prod.rc\n"} {
		if !strings.Contains(out, part) {
			t.Errorf("info lacks %q:\n%s", part, out)
		}
	}
	if strings.Contains(out, "session-pw") {
		t.Error("password leaked")
	}
	if h.stderr.Len() != 0 {
		t.Errorf("unexpected stderr: %q", h.stderr.String())
	}

	h.rc("prod.rc", "export OS_AUTH_URL=https://changed/v3\n")
	h.expectCode(0, "info")
	if !strings.Contains(h.stderr.String(), `"ostie ctx prod" will reload it`) {
		t.Errorf("stale warning missing: %q", h.stderr.String())
	}
	h.expectCode(0, "info", "--json")
	if !strings.Contains(h.stdout.String(), `"stale": true`) {
		t.Errorf("JSON should report stale: %s", h.stdout.String())
	}
}

func TestCtxOutsideSessionStartsSession(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.env["OS_TOKEN"] = "leftover"

	h.expectCode(0, "ctx", "prod")
	if len(h.prompts) != 1 || h.prompts[0] != "jan" {
		t.Errorf("prompts = %v, want [jan]", h.prompts)
	}
	if len(h.runs) != 1 {
		t.Fatalf("runs = %d", len(h.runs))
	}
	o := h.runs[0]
	if o.Loaded.Context.Name != "prod" || o.Password != "secret" || o.ShellPath != "/bin/bash" || o.OstieBin != "/opt/ostie/bin/ostie" {
		t.Errorf("RunOptions = %+v", o)
	}
	if o.Loaded.Result.Env["OS_AUTH_URL"] != "https://prod/v3" {
		t.Errorf("loaded env = %v", o.Loaded.Result.Env)
	}
}

func TestSessionExitCodePropagated(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.runCode = 42
	h.expectCode(42, "ctx", "dev")
	if h.stderr.Len() != 0 {
		t.Errorf("unexpected stderr: %q", h.stderr.String())
	}

	h.runCode, h.runError = 0, errors.New("boom")
	h.expectCode(1, "ctx", "dev")
	if !strings.Contains(h.stderr.String(), "boom") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestPasswordErrors(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()

	h.promptFn = func(string) (string, error) { return "", session.ErrCancelled }
	h.expectCode(130, "ctx", "prod")
	if len(h.runs) != 0 {
		t.Error("session started after cancelled prompt")
	}

	h.promptFn = func(string) (string, error) { return "", session.ErrNoTerminal }
	h.expectCode(1, "ctx", "prod")
	if !strings.Contains(h.stderr.String(), "cannot ask for the password") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestCtxInSessionSwitches(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	sd := h.enterSession("dev", "", true)
	h.env["OS_REGION_NAME"] = "old"

	h.expectCode(0, "ctx", "prod")
	if len(h.prompts) != 0 || len(h.runs) != 0 {
		t.Errorf("switch must not prompt or start a session: prompts=%v runs=%d", h.prompts, len(h.runs))
	}
	script, err := os.ReadFile(filepath.Join(sd, shell.EnvFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"unset OS_REGION_NAME", "export OS_AUTH_URL='https://prod/v3'", "export OSTIE_PREV_CONTEXT='dev'", "export OSTIE_CONTEXT='prod'"} {
		if !strings.Contains(string(script), part) {
			t.Errorf("switch script lacks %q:\n%s", part, script)
		}
	}
	if strings.Contains(string(script), "OS_PASSWORD") {
		t.Errorf("switch script touches the password:\n%s", script)
	}
	if st, _ := session.ReadState(sd); st.Context != "prod" {
		t.Errorf("state = %+v", st)
	}
}

func TestCtxDash(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()

	h.expectCode(1, "ctx", "-")
	if !strings.Contains(h.stderr.String(), "not in an ostie session") {
		t.Errorf("stderr = %q", h.stderr.String())
	}

	sd := h.enterSession("prod", "", true)
	h.expectCode(1, "ctx", "-")
	if !strings.Contains(h.stderr.String(), "no previous context") {
		t.Errorf("stderr = %q", h.stderr.String())
	}

	h.env[session.EnvPrevContext] = "dev"
	h.expectCode(0, "ctx", "-")
	script, _ := os.ReadFile(filepath.Join(sd, shell.EnvFile))
	if !strings.Contains(string(script), "export OSTIE_CONTEXT='dev'") || !strings.Contains(string(script), "export OSTIE_PREV_CONTEXT='prod'") {
		t.Errorf("switch script:\n%s", script)
	}
}

func TestNestedShellStartsSessionWithSessionPassword(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	sd := h.enterSession("dev", "", false)

	h.expectCode(0, "ctx", "prod")
	if len(h.prompts) != 0 {
		t.Errorf("nested shell should reuse the session password, prompts = %v", h.prompts)
	}
	if len(h.runs) != 1 || h.runs[0].Password != "session-pw" {
		t.Fatalf("runs = %+v", h.runs)
	}
	if _, err := os.Stat(filepath.Join(sd, shell.EnvFile)); err == nil {
		t.Error("nested shell must not write a switch script for the outer session")
	}
}

func TestRootWithDefault(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.setDefault("prod.rc")

	h.expectCode(0)
	if h.picks != 0 || len(h.runs) != 1 || h.runs[0].Loaded.Context.Name != "prod" {
		t.Errorf("picks=%d runs=%+v", h.picks, h.runs)
	}
}

func TestRootWithoutDefault(t *testing.T) {
	t.Run("several contexts use the picker", func(t *testing.T) {
		h := newHarness(t)
		h.standardContexts()
		h.pickFn = func(cfg *config.Config, current string) (config.Context, error) {
			return cfg.Get("dev")
		}
		h.expectCode(0)
		if h.picks != 1 || len(h.runs) != 1 || h.runs[0].Loaded.Context.Name != "dev" {
			t.Errorf("picks=%d runs=%+v", h.picks, h.runs)
		}
	})

	t.Run("cancelled picker", func(t *testing.T) {
		h := newHarness(t)
		h.standardContexts()
		h.pickFn = func(*config.Config, string) (config.Context, error) { return config.Context{}, session.ErrCancelled }
		h.expectCode(130)
		if len(h.prompts) != 0 || len(h.runs) != 0 {
			t.Error("nothing should happen after cancelling the picker")
		}
	})

	t.Run("single context is chosen without the picker", func(t *testing.T) {
		h := newHarness(t)
		h.rc("only-openrc.sh", "export OS_USERNAME=jan\n")
		h.expectCode(0)
		if h.picks != 0 || len(h.runs) != 1 || h.runs[0].Loaded.Context.Name != "only" {
			t.Errorf("picks=%d runs=%+v", h.picks, h.runs)
		}
	})

	t.Run("no contexts", func(t *testing.T) {
		h := newHarness(t)
		h.expectCode(1)
		if !strings.Contains(h.stderr.String(), "no contexts found in "+h.dir) {
			t.Errorf("stderr = %q", h.stderr.String())
		}
	})
}

func TestRootInSessionActsLikeCtx(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.setDefault("prod.rc")
	sd := h.enterSession("prod", "", true)
	h.pickFn = func(cfg *config.Config, current string) (config.Context, error) {
		if current != "prod" {
			t.Errorf("picker current = %q, want prod", current)
		}
		return cfg.Get("dev")
	}

	h.expectCode(0)
	if h.picks != 1 || len(h.runs) != 0 {
		t.Errorf("picks=%d runs=%d", h.picks, len(h.runs))
	}
	script, _ := os.ReadFile(filepath.Join(sd, shell.EnvFile))
	if !strings.Contains(string(script), "export OSTIE_CONTEXT='dev'") {
		t.Errorf("switch script:\n%s", script)
	}
}

func TestWarningsAreShown(t *testing.T) {
	h := newHarness(t)
	h.rc("a.rc", "export OS_USERNAME=jan\nsomething odd\n")
	h.rc("b.rc", "export OS_USERNAME=anna\n")

	h.expectCode(0, "info", "a")
	errOut := h.stderr.String()
	if !strings.Contains(errOut, "ostie: warning: ") || !strings.Contains(errOut, "a.rc:2: unrecognized line") {
		t.Errorf("parser warning missing: %q", errOut)
	}
	if !strings.Contains(errOut, "different OS_USERNAME") {
		t.Errorf("username warning missing: %q", errOut)
	}
}

func TestParseErrorFails(t *testing.T) {
	h := newHarness(t)
	h.rc("bad.rc", "export OS_AUTH_URL=$(evil)\n")
	h.expectCode(1, "ctx", "bad")
	if !strings.Contains(h.stderr.String(), "bad.rc:1:") || len(h.runs) != 0 || len(h.prompts) != 0 {
		t.Errorf("stderr = %q, runs = %d, prompts = %d", h.stderr.String(), len(h.runs), len(h.prompts))
	}
}

func TestPickUnavailable(t *testing.T) {
	h := newHarness(t)
	h.standardContexts()
	h.app.Pick = pickUnavailable
	h.expectCode(1, "ctx")
	if !strings.Contains(h.stderr.String(), "available: dev, prod") {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}
