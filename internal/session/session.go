// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package session manages ostie sessions: detecting whether ostie runs inside
// one, starting the session shell, switching the context of a running
// session and prompting for the password.
package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/coreit-pl/openstack-ostie/internal/shell"
)

// Session environment variables.
const (
	EnvSessionDir  = "OSTIE_SESSION_DIR"
	EnvShellPID    = "OSTIE_SHELL_PID"
	EnvContext     = "OSTIE_CONTEXT"
	EnvPrevContext = "OSTIE_PREV_CONTEXT"
	EnvPassword    = "OS_PASSWORD"
)

// sessionVars are removed from the environment inherited by a new session
// (they may come from an outer session). User settings such as OSTIE_DIR
// and OSTIE_NO_PROMPT are kept.
var sessionVars = []string{EnvSessionDir, EnvShellPID, EnvContext, EnvPrevContext, "OSTIE_ORIG_ZDOTDIR"}

// Status describes the session ostie was invoked from.
type Status struct {
	// InSession is true when OSTIE_SESSION_DIR names an existing directory.
	InSession bool
	// Direct is true when ostie was invoked by the session shell itself
	// (through its ostie function), so a context switch can be applied.
	// It is false in a shell started manually inside the session.
	Direct bool
	// Dir is the session directory.
	Dir string
	// Context and Previous are the current and previous context names.
	Context, Previous string
	// Password is the session password (OS_PASSWORD), if set.
	Password string
}

// Detect inspects the environment. ppid is the parent process ID of ostie.
func Detect(getenv func(string) string, ppid int) Status {
	st := Status{
		Dir:      getenv(EnvSessionDir),
		Context:  getenv(EnvContext),
		Previous: getenv(EnvPrevContext),
		Password: getenv(EnvPassword),
	}
	if st.Dir != "" {
		if fi, err := os.Stat(st.Dir); err == nil && fi.IsDir() {
			st.InSession = true
		}
	}
	st.Direct = st.InSession && getenv(EnvShellPID) == strconv.Itoa(ppid)
	return st
}

// DetectCurrent is Detect for the current process.
func DetectCurrent() Status {
	return Detect(os.Getenv, os.Getppid())
}

// baseDir returns the parent directory for session directories.
func baseDir(getenv func(string) string) string {
	if d := getenv("XDG_RUNTIME_DIR"); d != "" && filepath.IsAbs(d) {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			return d
		}
	}
	return os.TempDir()
}

// RunOptions configures a new session.
type RunOptions struct {
	// Loaded is the initial context.
	Loaded *Loaded
	// Password is the session password.
	Password string
	// ShellPath is the shell to run (usually $SHELL).
	ShellPath string
	// OstieBin is the absolute path of the ostie executable.
	OstieBin string
	// Environ is the environment to start from (usually os.Environ()).
	Environ []string
	// BaseDir is the parent of the session directory; "" picks
	// $XDG_RUNTIME_DIR or the system temporary directory.
	BaseDir string

	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Run starts a session shell and waits for it to exit. It returns the
// shell's exit code (128+N if the shell was killed by signal N). The session
// directory is removed afterwards.
func Run(o RunOptions) (int, error) {
	kind, err := shell.DetectKind(o.ShellPath)
	if err != nil {
		return 1, err
	}

	lookup := envLookup(o.Environ)
	base := o.BaseDir
	if base == "" {
		base = baseDir(func(k string) string { v, _ := lookup(k); return v })
	}
	// MkdirTemp: unpredictable name, mode 0700 — safe in a shared /tmp.
	dir, err := os.MkdirTemp(base, fmt.Sprintf("ostie-%d-", os.Getpid()))
	if err != nil {
		return 1, fmt.Errorf("create session directory: %w", err)
	}
	defer os.RemoveAll(dir)

	if err := WriteState(dir, o.Loaded.State()); err != nil {
		return 1, err
	}
	launch, err := shell.Prepare(shell.Options{
		Kind:       kind,
		ShellPath:  o.ShellPath,
		SessionDir: dir,
		OstieBin:   o.OstieBin,
		Getenv:     lookup,
	})
	if err != nil {
		return 1, err
	}

	cmd := exec.Command(launch.Path)
	cmd.Args = launch.Args
	cmd.Env = launch.Env(sessionEnviron(o.Environ, dir, o.Loaded, o.Password))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Stdin, o.Stdout, o.Stderr

	// While the shell runs, Ctrl+C and Ctrl+\ belong to it: ostie ignores
	// them. Termination signals are forwarded so that the shell can exit and
	// the session directory is still cleaned up.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	if err := cmd.Start(); err != nil {
		return 1, fmt.Errorf("start %s: %w", o.ShellPath, err)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case s := <-sigs:
				if s == syscall.SIGTERM || s == syscall.SIGHUP {
					_ = cmd.Process.Signal(s)
				}
			case <-done:
				return
			}
		}
	}()

	return exitCode(cmd.Wait())
}

// exitCode converts the result of exec.Cmd.Wait to an exit code.
func exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return ee.ExitCode(), nil
	}
	return 1, err
}

// sessionEnviron builds the environment of a new session shell: the base
// environment without OS_* and stale session variables, plus the context
// variables, the password and the session variables.
func sessionEnviron(base []string, dir string, l *Loaded, password string) []string {
	drop := map[string]bool{}
	for _, k := range sessionVars {
		drop[k] = true
	}
	out := make([]string, 0, len(base)+len(l.Result.Env)+4)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OS_") || drop[k] {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range l.Result.Env.Keys() {
		if k == EnvPassword {
			continue
		}
		out = append(out, k+"="+l.Result.Env[k])
	}
	return append(out,
		EnvPassword+"="+password,
		EnvSessionDir+"="+dir,
		EnvContext+"="+l.Context.Name,
		EnvPrevContext+"=",
	)
}

// envLookup returns a lookup function over an environment list.
func envLookup(environ []string) func(string) (string, bool) {
	m := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

// Switch prepares a context switch of the running session: it writes the
// switch script sourced by the session shell's ostie function and updates
// the state file. environ is ostie's own environment (inherited from the
// session shell).
func Switch(st Status, environ []string, l *Loaded) error {
	if !st.Direct {
		return errors.New("not invoked by the session shell; cannot switch its context")
	}
	script, err := shell.SwitchScript(environ, l.Result.Env, l.Context.Name, st.Context)
	if err != nil {
		return err
	}
	if err := shell.WriteSwitchScript(st.Dir, script); err != nil {
		return err
	}
	// Keep the state consistent with what the shell will load: without the
	// state update the switch is withdrawn.
	if err := WriteState(st.Dir, l.State()); err != nil {
		_ = os.Remove(filepath.Join(st.Dir, shell.EnvFile))
		return err
	}
	return nil
}
