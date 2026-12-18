// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package execx implements "ostie exec": running a command in one or more
// contexts without changing the current session.
package execx

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/coreit-pl/openstack-ostie/internal/session"
)

// Options configures a run.
type Options struct {
	// Contexts to run the command in, in order. At least one.
	Contexts []*session.Loaded
	// Command is the program and its arguments.
	Command []string
	// Password is set as OS_PASSWORD.
	Password string
	// ExitEarly stops after the first failing command (multiple contexts).
	ExitEarly bool
	// NullStdin gives the command /dev/null as stdin (the real stdin was
	// consumed by --password-stdin).
	NullStdin bool
	// Environ is the base environment (usually os.Environ()).
	Environ []string

	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Runner runs commands; tests replace its system calls.
type Runner struct {
	// lookPath resolves the command.
	lookPath func(file string) (string, error)
	// execve replaces the current process (single context).
	execve func(path string, argv, env []string, nullStdin bool) error
}

// NewRunner returns a Runner using the real system calls.
func NewRunner() *Runner {
	return &Runner{lookPath: exec.LookPath, execve: execve}
}

// Run is NewRunner().Run.
func Run(o Options) (int, error) {
	return NewRunner().Run(o)
}

// execve replaces the process with the command, optionally with /dev/null
// as stdin.
func execve(path string, argv, env []string, nullStdin bool) error {
	if nullStdin {
		f, err := os.Open(os.DevNull)
		if err != nil {
			return err
		}
		if err := unix.Dup2(int(f.Fd()), 0); err != nil {
			return fmt.Errorf("redirect stdin: %w", err)
		}
	}
	return unix.Exec(path, argv, env)
}

// Run executes the command and returns its exit code. With a single context
// the ostie process is replaced by the command, so Run only returns on
// error. With several contexts the command runs once per context, in order;
// the result is 0 if all succeeded, otherwise the exit code of the last
// failing command (or of the first one with ExitEarly). An error comes with
// the exit code to use: 127 if the command was not found, 126 if it cannot be
// executed, 1 otherwise.
func (r *Runner) Run(o Options) (int, error) {
	if len(o.Contexts) == 0 {
		return 1, errors.New("no contexts")
	}
	if len(o.Command) == 0 {
		return 1, errors.New("no command")
	}
	path, err := r.lookPath(o.Command[0])
	if err != nil {
		return lookPathError(o.Command[0], err)
	}

	if len(o.Contexts) == 1 {
		env := Environ(o.Environ, o.Contexts[0], o.Password)
		if err := r.execve(path, o.Command, env, o.NullStdin); err != nil {
			return 126, fmt.Errorf("%s: %w", o.Command[0], err)
		}
		return 0, nil // not reached with the real execve
	}
	return r.runEach(path, o)
}

// lookPathError maps a failed command lookup to an exit code, following
// shell conventions: 127 if there is no such command, 126 if it exists but
// cannot be executed (no execute permission, a directory, found through a
// relative $PATH entry).
func lookPathError(name string, err error) (int, error) {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return 127, fmt.Errorf("%s: command not found", name)
	}
	var ee *exec.Error
	if errors.As(err, &ee) {
		err = ee.Err
	}
	return 126, fmt.Errorf("%s: %w", name, err)
}

// interrupt reports whether s is sent by the terminal to the whole
// foreground process group (Ctrl+C, Ctrl+\): the command already receives
// it, so it is not forwarded, but it ends the loop.
func interrupt(s os.Signal) bool {
	return s == syscall.SIGINT || s == syscall.SIGQUIT
}

func (r *Runner) runEach(path string, o Options) (int, error) {
	// Interrupts reach the command directly (same process group) and also
	// end the loop; termination signals are forwarded to the command. A
	// signal sent to ostie alone with kill(1) is therefore only forwarded if
	// it is SIGTERM or SIGHUP.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	// pending returns a signal received but not yet handled, if any.
	pending := func() os.Signal {
		select {
		case s := <-sigs:
			return s
		default:
			return nil
		}
	}
	stopped := func(s os.Signal) int { return 128 + int(s.(syscall.Signal)) }

	result := 0
	for _, l := range o.Contexts {
		// A signal that arrived between two commands ends the loop before
		// the next one starts.
		if s := pending(); s != nil {
			return stopped(s), nil
		}
		fmt.Fprintf(o.Stderr, "==> %s\n", l.Context.Name)

		cmd := exec.Command(path)
		cmd.Args = o.Command
		cmd.Env = Environ(o.Environ, l, o.Password)
		if !o.NullStdin {
			cmd.Stdin = o.Stdin
		}
		cmd.Stdout, cmd.Stderr = o.Stdout, o.Stderr
		if err := cmd.Start(); err != nil {
			return 126, fmt.Errorf("%s: %w", o.Command[0], err)
		}

		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var got os.Signal
		var waitErr error
	wait:
		for {
			select {
			case s := <-sigs:
				got = s
				if !interrupt(s) {
					_ = cmd.Process.Signal(s)
				}
			case waitErr = <-done:
				break wait
			}
		}
		// The command may exit on Ctrl+C before ostie's own copy of the
		// signal is delivered. A command killed by an interrupt signal means
		// the user interrupted it (the usual convention for parents of
		// interrupted children); a command that caught it and exited on its
		// own takes long enough for the signal to be pending by now.
		if got == nil {
			got = pending()
		}
		if got == nil && cmd.ProcessState != nil {
			if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() && interrupt(ws.Signal()) {
				got = ws.Signal()
			}
		}

		code, err := session.ExitCode(waitErr)
		if err != nil {
			return 1, err
		}
		if got != nil {
			return stopped(got), nil
		}
		if code != 0 {
			result = code
			if o.ExitEarly {
				return code, nil
			}
		}
	}
	return result, nil
}

// Environ builds the command's environment: base without OS_* variables,
// OSTIE_CONTEXT and OSTIE_SHELL_PID, plus the context's variables,
// OS_PASSWORD and OSTIE_CONTEXT. Without OSTIE_SHELL_PID an ostie started by
// the command never counts as invoked by the session shell, so it cannot
// switch the session's context (with a single context the command keeps
// ostie's PID, so its parent is the session shell).
func Environ(base []string, l *session.Loaded, password string) []string {
	out := make([]string, 0, len(base)+len(l.Result.Env)+2)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OS_") || k == session.EnvContext || k == session.EnvShellPID {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range l.Result.Env.Keys() {
		if k != session.EnvPassword {
			out = append(out, k+"="+l.Result.Env[k])
		}
	}
	return append(out,
		session.EnvPassword+"="+password,
		session.EnvContext+"="+l.Context.Name,
	)
}
