// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package session

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/rc"
	"github.com/coreit-pl/openstack-ostie/internal/shell"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func loadedFixture(t *testing.T) *Loaded {
	t.Helper()
	p := filepath.Join(t.TempDir(), "prod.rc")
	writeFile(t, p, "export OS_AUTH_URL=https://prod/v3\nexport OS_USERNAME=jan\n")
	l, err := Load(config.Context{Name: "prod", Path: p})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// --- password ---

func noRaw() (func(), error) { return func() {}, nil }

type fakeTTY struct {
	in  io.Reader
	out bytes.Buffer
}

func (f *fakeTTY) Read(p []byte) (int, error)  { return f.in.Read(p) }
func (f *fakeTTY) Write(p []byte) (int, error) { return f.out.Write(p) }

func TestReadPassword(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr error
	}{
		{"simple", "secret\r", "secret", nil},
		{"newline", "secret\n", "secret", nil},
		{"special characters", "p@ss w'rd\"$`\r", "p@ss w'rd\"$`", nil},
		{"utf-8", "zażółć\r", "zażółć", nil},
		{"backspace", "secrex\x7ft\r", "secret", nil},
		{"backspace over utf-8", "abż\x7f\x08c\r", "ac", nil},
		{"backspace on empty", "\x7f\x7fok\r", "ok", nil},
		{"ctrl+u clears", "wrong\x15right\r", "right", nil},
		{"arrow keys skipped", "se\x1b[Dcr\x1bOAet\r", "secret", nil},
		{"other control characters ignored", "se\x01cr\tet\r", "secret", nil},
		{"ctrl+c cancels", "secr\x03et\r", "", ErrCancelled},
		{"ctrl+d on empty cancels", "\x04", "", ErrCancelled},
		{"ctrl+d with input ignored", "se\x04cret\r", "secret", nil},
		{"eof on empty cancels", "", "", ErrCancelled},
		{"eof with input returns it", "secret", "secret", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readPassword(strings.NewReader(tt.input))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("password = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPromptPassword(t *testing.T) {
	t.Run("with user, empty answer asked again", func(t *testing.T) {
		tty := &fakeTTY{in: strings.NewReader("\r\rsecret\r")}
		restored := 0
		makeRaw := func() (func(), error) { return func() { restored++ }, nil }
		pw, err := promptPassword(tty, makeRaw, "jan")
		if err != nil || pw != "secret" {
			t.Fatalf("got %q, %v", pw, err)
		}
		prompt := "OpenStack password for jan: "
		if got := strings.Count(tty.out.String(), prompt); got != 3 {
			t.Errorf("prompt shown %d times, want 3; output %q", got, tty.out.String())
		}
		if restored != 3 {
			t.Errorf("terminal restored %d times, want 3", restored)
		}
		if strings.Contains(tty.out.String(), "secret") {
			t.Error("password echoed")
		}
	})

	t.Run("without user", func(t *testing.T) {
		tty := &fakeTTY{in: strings.NewReader("x\r")}
		if _, err := promptPassword(tty, noRaw, ""); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(tty.out.String(), "OpenStack password: ") {
			t.Errorf("output %q", tty.out.String())
		}
	})

	t.Run("cancel restores terminal", func(t *testing.T) {
		tty := &fakeTTY{in: strings.NewReader("\x03")}
		restored := false
		_, err := promptPassword(tty, func() (func(), error) { return func() { restored = true }, nil }, "")
		if !errors.Is(err, ErrCancelled) || !restored {
			t.Errorf("err = %v, restored = %v", err, restored)
		}
	})

	t.Run("raw mode failure", func(t *testing.T) {
		tty := &fakeTTY{in: strings.NewReader("x\r")}
		boom := errors.New("boom")
		if _, err := promptPassword(tty, func() (func(), error) { return nil, boom }, ""); !errors.Is(err, boom) {
			t.Errorf("err = %v", err)
		}
	})
}

// --- state ---

func TestLoadAndState(t *testing.T) {
	l := loadedFixture(t)
	if l.Result.Env["OS_AUTH_URL"] != "https://prod/v3" {
		t.Errorf("Env = %v", l.Result.Env)
	}
	if len(l.SHA256) != 64 {
		t.Errorf("SHA256 = %q", l.SHA256)
	}

	dir := t.TempDir()
	if err := WriteState(dir, l.State()); err != nil {
		t.Fatal(err)
	}
	st, err := ReadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st != l.State() {
		t.Errorf("ReadState = %+v, want %+v", st, l.State())
	}
	if fi, _ := os.Stat(filepath.Join(dir, StateFile)); fi.Mode().Perm() != 0o600 {
		t.Errorf("state perm = %o", fi.Mode().Perm())
	}

	if stale, err := st.Stale(); err != nil || stale {
		t.Errorf("Stale = %v, %v; want false", stale, err)
	}
	writeFile(t, st.File, "export OS_AUTH_URL=https://changed/v3\n")
	if stale, err := st.Stale(); err != nil || !stale {
		t.Errorf("after change Stale = %v, %v; want true", stale, err)
	}
	os.Remove(st.File)
	if stale, err := st.Stale(); err != nil || !stale {
		t.Errorf("after removal Stale = %v, %v; want true", stale, err)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(config.Context{Name: "x", Path: filepath.Join(t.TempDir(), "missing.rc")}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	p := filepath.Join(t.TempDir(), "bad.rc")
	writeFile(t, p, "export OS_AUTH_URL=$X\n")
	var perr *rc.Error
	if _, err := Load(config.Context{Name: "bad", Path: p}); !errors.As(err, &perr) {
		t.Errorf("parse error: %v", err)
	}
}

func TestReadStateMissing(t *testing.T) {
	if _, err := ReadState(t.TempDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}

// --- detection ---

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	st := Detect(env(nil), 100)
	if st.InSession || st.Direct {
		t.Errorf("outside session: %+v", st)
	}

	in := map[string]string{
		EnvSessionDir:  dir,
		EnvShellPID:    "100",
		EnvContext:     "prod",
		EnvPrevContext: "dev",
		EnvPassword:    "pw",
	}
	st = Detect(env(in), 100)
	want := Status{InSession: true, Direct: true, Dir: dir, Context: "prod", Previous: "dev", Password: "pw"}
	if st != want {
		t.Errorf("direct: %+v, want %+v", st, want)
	}

	st = Detect(env(in), 200)
	if !st.InSession || st.Direct {
		t.Errorf("nested shell: %+v", st)
	}

	in[EnvSessionDir] = filepath.Join(dir, "gone")
	st = Detect(env(in), 100)
	if st.InSession || st.Direct {
		t.Errorf("missing session dir: %+v", st)
	}
}

func TestBaseDir(t *testing.T) {
	d := t.TempDir()
	if got := baseDir(func(string) string { return d }); got != d {
		t.Errorf("baseDir = %q, want %q", got, d)
	}
	if got := baseDir(func(string) string { return "relative" }); got != os.TempDir() {
		t.Errorf("relative XDG_RUNTIME_DIR: %q", got)
	}
	if got := baseDir(func(string) string { return filepath.Join(d, "missing") }); got != os.TempDir() {
		t.Errorf("missing XDG_RUNTIME_DIR: %q", got)
	}
}

// --- environment ---

func TestSessionEnviron(t *testing.T) {
	l := loadedFixture(t)
	l.Result.Env["OS_PASSWORD"] = "from-file-must-not-win"
	base := []string{
		"PATH=/usr/bin",
		"OS_TOKEN=old",
		"OS_PASSWORD=old",
		"OSTIE_SESSION_DIR=/outer",
		"OSTIE_SHELL_PID=1",
		"OSTIE_CONTEXT=outer",
		"OSTIE_PREV_CONTEXT=x",
		"OSTIE_ORIG_ZDOTDIR=/z",
		"OSTIE_DIR=/cfg",
		"OSTIE_NO_PROMPT=1",
	}
	got := sessionEnviron(base, "/s", l, "pw")
	want := []string{
		"PATH=/usr/bin",
		"OSTIE_DIR=/cfg",
		"OSTIE_NO_PROMPT=1",
		"OS_AUTH_URL=https://prod/v3",
		"OS_USERNAME=jan",
		"OS_PASSWORD=pw",
		"OSTIE_SESSION_DIR=/s",
		"OSTIE_CONTEXT=prod",
		"OSTIE_PREV_CONTEXT=",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sessionEnviron =\n%v\nwant\n%v", got, want)
	}
}

// --- switch ---

func TestSwitch(t *testing.T) {
	dir := t.TempDir()
	l := loadedFixture(t)
	st := Status{InSession: true, Direct: true, Dir: dir, Context: "dev"}

	if err := Switch(st, []string{"OS_REGION_NAME=x", "OS_PASSWORD=pw"}, l); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, shell.EnvFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"unset OS_REGION_NAME\n", "export OS_AUTH_URL='https://prod/v3'\n", "export OSTIE_PREV_CONTEXT='dev'\n", "export OSTIE_CONTEXT='prod'\n"} {
		if !strings.Contains(string(script), part) {
			t.Errorf("script lacks %q:\n%s", part, script)
		}
	}
	if s, _ := ReadState(dir); s != l.State() {
		t.Errorf("state = %+v, want %+v", s, l.State())
	}

	st.Direct = false
	if err := Switch(st, nil, l); err == nil {
		t.Error("expected error when not invoked by the session shell")
	}
}

func TestSwitchStateFailureWithdrawsScript(t *testing.T) {
	dir := t.TempDir()
	// A directory where the state file should be makes the rename fail.
	if err := os.Mkdir(filepath.Join(dir, StateFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateFile, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	st := Status{InSession: true, Direct: true, Dir: dir}
	if err := Switch(st, nil, loadedFixture(t)); err == nil {
		t.Fatal("expected error")
	}
	if _, err := os.Stat(filepath.Join(dir, shell.EnvFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("switch script should have been removed, stat: %v", err)
	}
}

// --- run ---

func TestExitCodeConversion(t *testing.T) {
	if c, err := ExitCode(nil); c != 0 || err != nil {
		t.Errorf("nil: %d, %v", c, err)
	}
	if c, err := ExitCode(exec.Command("sh", "-c", "exit 5").Run()); c != 5 || err != nil {
		t.Errorf("exit 5: %d, %v", c, err)
	}
	if c, err := ExitCode(exec.Command("sh", "-c", "kill -TERM $$").Run()); c != 128+15 || err != nil {
		t.Errorf("SIGTERM: %d, %v", c, err)
	}
	other := errors.New("other")
	if c, err := ExitCode(other); c != 1 || err != other {
		t.Errorf("other: %d, %v", c, err)
	}
}

func TestRunBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".bashrc"), "PS1='$ '\n")
	base := t.TempDir()

	var stdout bytes.Buffer
	// An interactive shell reading commands from a pipe.
	input := `echo "CTX=$OSTIE_CONTEXT"
echo "URL=$OS_AUTH_URL"
echo "PW=$OS_PASSWORD"
echo "TOKEN=${OS_TOKEN-unset}"
echo "DIR=$OSTIE_SESSION_DIR"
echo "STATE=$(cat "$OSTIE_SESSION_DIR/state.json" | tr -d ' \n')"
echo "PID=$([ "$OSTIE_SHELL_PID" = "$$" ] && echo ok)"
exit 7
`
	code, err := Run(RunOptions{
		Loaded:    loadedFixture(t),
		Password:  "s3cr'et",
		ShellPath: bash,
		OstieBin:  "/bin/true",
		Environ:   []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TERM=dumb", "OS_TOKEN=leak"},
		BaseDir:   base,
		Stdin:     strings.NewReader(input),
		Stdout:    &stdout,
		Stderr:    io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	if code != 7 {
		t.Errorf("exit code = %d, want 7", code)
	}

	got := map[string]string{}
	for _, line := range strings.Split(stdout.String(), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			got[k] = v
		}
	}
	for k, v := range map[string]string{"CTX": "prod", "URL": "https://prod/v3", "PW": "s3cr'et", "TOKEN": "unset", "PID": "ok"} {
		if got[k] != v {
			t.Errorf("%s = %q, want %q (stdout %q)", k, got[k], v, stdout.String())
		}
	}
	if !strings.HasPrefix(got["DIR"], filepath.Join(base, "ostie-")) {
		t.Errorf("session dir %q not under %q", got["DIR"], base)
	}
	if !strings.Contains(got["STATE"], `"context":"prod"`) {
		t.Errorf("state.json = %q", got["STATE"])
	}
	if _, err := os.Stat(got["DIR"]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("session directory not removed: %v", err)
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Errorf("leftovers in base dir: %v", entries)
	}
}

func TestRunErrors(t *testing.T) {
	l := loadedFixture(t)
	if _, err := Run(RunOptions{Loaded: l, ShellPath: "/usr/bin/fish", OstieBin: "/bin/true", BaseDir: t.TempDir()}); err == nil {
		t.Error("expected error for unsupported shell")
	}
	if _, err := Run(RunOptions{Loaded: l, ShellPath: "/bin/bash", OstieBin: "/bin/true", BaseDir: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("expected error for missing base dir")
	}
	base := t.TempDir()
	if _, err := Run(RunOptions{Loaded: l, ShellPath: filepath.Join(t.TempDir(), "bash"), OstieBin: "/bin/true", BaseDir: base}); err == nil {
		t.Error("expected error for missing shell binary")
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Errorf("session directory not removed after failure: %v", entries)
	}
}
