// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package execx implements "ostie exec": running a command in one or more
// contexts without changing the current session.
package execx

import (
	"errors"
	"fmt"
	"io"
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
// the exit code to use: 127 if the command was not found, 1 otherwise.
func (r *Runner) Run(o Options) (int, error) {
	if len(o.Contexts) == 0 {
		return 1, errors.New("no contexts")
	}
	if len(o.Command) == 0 {
		return 1, errors.New("no command")
	}
	path, err := r.lookPath(o.Command[0])
	if err != nil {
		return 127, fmt.Errorf("%s: command not found", o.Command[0])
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

func (r *Runner) runEach(path string, o Options) (int, error) {
	// Ctrl+C reaches the command directly (same process group) and also
	// ends the loop; termination signals are forwarded to the command.
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)

	result := 0
	for _, l := range o.Contexts {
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
				if s != syscall.SIGINT {
					_ = cmd.Process.Signal(s)
				}
			case waitErr = <-done:
				break wait
			}
		}

		code, err := session.ExitCode(waitErr)
		if err != nil {
			return 1, err
		}
		if got != nil {
			return 128 + int(got.(syscall.Signal)), nil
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

// Environ builds the command's environment: base without OS_* variables and
// OSTIE_CONTEXT, plus the context's variables, OS_PASSWORD and
// OSTIE_CONTEXT.
func Environ(base []string, l *session.Loaded, password string) []string {
	out := make([]string, 0, len(base)+len(l.Result.Env)+2)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OS_") || k == session.EnvContext {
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
