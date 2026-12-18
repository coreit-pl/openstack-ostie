// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package cli implements the ostie command line.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/execx"
	"github.com/coreit-pl/openstack-ostie/internal/info"
	"github.com/coreit-pl/openstack-ostie/internal/picker"
	"github.com/coreit-pl/openstack-ostie/internal/rc"
	"github.com/coreit-pl/openstack-ostie/internal/session"
	"github.com/coreit-pl/openstack-ostie/internal/version"
)

// App holds the dependencies of the command line; tests replace them.
type App struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer

	Getenv     func(string) string
	Environ    func() []string
	Getppid    func() int
	ConfigDir  func() (string, error)
	HomeDir    func() (string, error)
	Executable func() (string, error)

	// PromptPassword asks for the session password.
	PromptPassword func(user string) (string, error)
	// Pick lets the user choose a context interactively; current is the
	// name of the active context, if any. It returns session.ErrCancelled
	// when the user cancels.
	Pick func(cfg *config.Config, current string) (config.Context, error)
	// RunSession starts a session shell and returns its exit code.
	RunSession func(session.RunOptions) (int, error)
	// Exec runs a command in one or more contexts ("ostie exec").
	Exec func(execx.Options) (int, error)
}

// New returns an App wired to the real process environment.
func New() *App {
	return &App{
		Stdin:          os.Stdin,
		Stdout:         os.Stdout,
		Stderr:         os.Stderr,
		Getenv:         os.Getenv,
		Environ:        os.Environ,
		Getppid:        os.Getppid,
		ConfigDir:      config.Dir,
		HomeDir:        os.UserHomeDir,
		Executable:     os.Executable,
		PromptPassword: session.PromptPassword,
		Pick:           pick,
		RunSession:     session.Run,
		Exec:           execx.Run,
	}
}

// pick shows the terminal UI for choosing a context.
func pick(cfg *config.Config, current string) (config.Context, error) {
	home, _ := os.UserHomeDir()
	return picker.New(home).Pick(cfg, current)
}

// Main runs ostie with the given arguments and returns the exit code.
func Main(args []string) int {
	return New().Run(args)
}

// exitError ends ostie with a given exit code; err, if not nil, is printed.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit status %d", e.code)
	}
	return e.err.Error()
}

// usageError is a command line usage error (exit code 2).
type usageError struct{ err error }

func (e *usageError) Error() string { return e.err.Error() }

func usagef(format string, args ...any) error {
	return &usageError{fmt.Errorf(format, args...)}
}

// Run executes the command line and returns the exit code.
func (a *App) Run(args []string) int {
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetIn(a.Stdin)
	root.SetOut(a.Stdout)
	root.SetErr(a.Stderr)
	return a.exitCode(root.Execute())
}

func (a *App) exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.err != nil {
			fmt.Fprintf(a.Stderr, "ostie: %v\n", ee.err)
		}
		return ee.code
	}
	if errors.Is(err, session.ErrCancelled) {
		return 130
	}
	var ue *usageError
	if errors.As(err, &ue) {
		fmt.Fprintf(a.Stderr, "ostie: %v\nRun 'ostie --help' for usage.\n", ue.err)
		return 2
	}
	fmt.Fprintf(a.Stderr, "ostie: %v\n", err)
	return 1
}

func (a *App) warn(msg string) {
	fmt.Fprintf(a.Stderr, "ostie: warning: %s\n", msg)
}

func maxArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) > n {
			return usagef("%s: too many arguments", cmd.CommandPath())
		}
		return nil
	}
}

func (a *App) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "ostie",
		Short: "Switch between OpenStack contexts (RC files), kubie-style",
		Long: `ostie opens a subshell with an OpenStack context (RC file) loaded, asks for the
password once per session and lets you switch contexts without asking again.

Without arguments, ostie starts a session with the default context (default.rc)
or lets you choose one; inside a session it works like "ostie ctx".`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usagef("unknown command %q", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runRoot()
		},
		Version:           version.Get().String(),
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetVersionTemplate("ostie {{.Version}}\n" + version.Notice)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return &usageError{err} })

	ctxCmd := &cobra.Command{
		Use:   "ctx [name|-]",
		Short: "Choose or switch the context",
		Long: `Without a name, choose the context interactively. "-" switches back to the
previous context. Inside a session the context is switched without asking for
the password; outside, a new session is started.`,
		Args:              maxArgs(1),
		ValidArgsFunction: a.completeContexts(true),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			return a.runCtx(name)
		},
	}

	currentCmd := &cobra.Command{
		Use:   "current",
		Short: "Print the name of the current context",
		Long:  "Print the name of the current context. Outside a session nothing is printed and the exit code is 1.",
		Args:  maxArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runCurrent()
		},
	}

	var jsonOut bool
	infoCmd := &cobra.Command{
		Use:   "info [name]",
		Short: "Show details of the current or the given context",
		Long: `Show details of the current context (read from the environment) or of the
given context (read from its file). The password is never shown.`,
		Args:              maxArgs(1),
		ValidArgsFunction: a.completeContexts(false),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
			}
			return a.runInfo(name, jsonOut)
		},
	}
	infoCmd.Flags().BoolVar(&jsonOut, "json", false, "print as JSON")

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Print the version and license",
		Args:  maxArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(a.Stdout, "ostie %s\n%s", version.Get(), version.Notice)
			return nil
		},
	}

	completionCmd := &cobra.Command{
		Use:   "completion bash|zsh",
		Short: "Print a shell completion script",
		Long: `Print a completion script for bash or zsh. Load it from your shell's rc file:

  bash (~/.bashrc):  source <(ostie completion bash)
  zsh  (~/.zshrc):   source <(ostie completion zsh)`,
		ValidArgs: []string{"bash", "zsh"},
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 || (args[0] != "bash" && args[0] != "zsh") {
				return usagef("completion: expected one argument: bash or zsh")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == "bash" {
				return root.GenBashCompletionV2(a.Stdout, true)
			}
			return root.GenZshCompletion(a.Stdout)
		},
	}

	var exitEarly, passwordStdin bool
	execCmd := &cobra.Command{
		Use:   "exec <context|pattern>... [flags] -- <command> [args...]",
		Short: "Run a command in one or more contexts",
		Long: `Run a command with the environment of the given contexts, without changing the
current session. Patterns use glob syntax (*, ?, [...]) and should be quoted.
With several contexts the command runs once per context, in order, each
preceded by a "==> <context>" header on stderr.

The password is taken from --password-stdin, else from OS_PASSWORD (always set
inside a session), else asked for in the terminal.`,
		Example: `  ostie exec prod-waw -- openstack server list
  ostie exec 'prod-*' -- openstack quota show
  pass show openstack | ostie exec '*' --password-stdin -e -- openstack token issue`,
		Args: func(cmd *cobra.Command, args []string) error {
			dash := cmd.ArgsLenAtDash()
			switch {
			case dash < 0:
				return usagef(`exec: missing "--" before the command`)
			case dash == 0:
				return usagef("exec: no context given")
			case dash == len(args):
				return usagef(`exec: no command given after "--"`)
			}
			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if cmd.ArgsLenAtDash() >= 0 {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return a.completeContexts(false)(cmd, nil, toComplete)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			dash := cmd.ArgsLenAtDash()
			return a.runExec(args[:dash], args[dash:], exitEarly, passwordStdin)
		},
	}
	execCmd.Flags().BoolVarP(&exitEarly, "exit-early", "e", false, "stop at the first failing command (multiple contexts)")
	execCmd.Flags().BoolVar(&passwordStdin, "password-stdin", false, "read the password from the first line of stdin")

	root.AddCommand(ctxCmd, currentCmd, infoCmd, execCmd, versionCmd, completionCmd)
	return root
}

// completeContexts completes context names (and "-" inside a session with a
// previous context, for ctx).
func (a *App) completeContexts(withDash bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		dir, err := a.ConfigDir()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cfg, err := config.Discover(dir)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names := cfg.Names()
		if withDash && a.status().Previous != "" {
			names = append(names, "-")
		}
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}

func (a *App) status() session.Status {
	return session.Detect(a.Getenv, a.Getppid())
}

func (a *App) config() (*config.Config, error) {
	dir, err := a.ConfigDir()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Discover(dir)
	if err != nil {
		return nil, err
	}
	for _, w := range cfg.Warnings {
		a.warn(w)
	}
	return cfg, nil
}

func (a *App) load(ctx config.Context) (*session.Loaded, error) {
	l, err := session.Load(ctx)
	if err != nil {
		return nil, err
	}
	for _, w := range l.Result.Warnings {
		a.warn(w.String())
	}
	return l, nil
}

// choose picks a context when none was named.
func (a *App) choose(cfg *config.Config, st session.Status) (config.Context, error) {
	switch len(cfg.Contexts) {
	case 0:
		return config.Context{}, fmt.Errorf(
			"no contexts found in %s; put OpenStack RC files (*.rc or *-openrc.sh) there", cfg.Dir)
	case 1:
		return cfg.Contexts[0], nil
	}
	return a.Pick(cfg, st.Context)
}

// resolve finds the context for "ostie ctx [name|-]".
func (a *App) resolve(cfg *config.Config, st session.Status, name string) (config.Context, error) {
	switch name {
	case "":
		return a.choose(cfg, st)
	case "-":
		if !st.InSession {
			return config.Context{}, errors.New(`not in an ostie session; "ostie ctx -" needs a previous context`)
		}
		if st.Previous == "" {
			return config.Context{}, errors.New("no previous context in this session")
		}
		return cfg.Get(st.Previous)
	}
	return cfg.Get(name)
}

func (a *App) runRoot() error {
	st := a.status()
	if st.Direct {
		return a.runCtx("")
	}
	cfg, err := a.config()
	if err != nil {
		return err
	}
	var ctx config.Context
	if cfg.Default != "" {
		ctx, err = cfg.Get(cfg.Default)
	} else {
		ctx, err = a.choose(cfg, st)
	}
	if err != nil {
		return err
	}
	l, err := a.load(ctx)
	if err != nil {
		return err
	}
	return a.startSession(st, l)
}

func (a *App) runCtx(name string) error {
	st := a.status()
	cfg, err := a.config()
	if err != nil {
		return err
	}
	ctx, err := a.resolve(cfg, st, name)
	if err != nil {
		return err
	}
	l, err := a.load(ctx)
	if err != nil {
		return err
	}
	if st.Direct {
		return session.Switch(st, a.Environ(), l)
	}
	return a.startSession(st, l)
}

// startSession starts a new session shell. In a shell started manually
// inside a session the session password is reused.
func (a *App) startSession(st session.Status, l *session.Loaded) error {
	password := st.Password
	if !st.InSession || password == "" {
		var err error
		password, err = a.PromptPassword(l.Result.Env["OS_USERNAME"])
		if errors.Is(err, session.ErrNoTerminal) {
			return fmt.Errorf("cannot ask for the password: %w", err)
		}
		if err != nil {
			return err
		}
	}

	bin, err := a.Executable()
	if err != nil {
		return fmt.Errorf("cannot determine the ostie executable: %w", err)
	}
	if bin, err = filepath.Abs(bin); err != nil {
		return err
	}

	code, err := a.RunSession(session.RunOptions{
		Loaded:    l,
		Password:  password,
		ShellPath: a.Getenv("SHELL"),
		OstieBin:  bin,
		Environ:   a.Environ(),
		Stdin:     a.Stdin,
		Stdout:    a.Stdout,
		Stderr:    a.Stderr,
	})
	if err != nil {
		return err
	}
	if code != 0 {
		return &exitError{code: code}
	}
	return nil
}

func (a *App) runCurrent() error {
	st := a.status()
	if !st.InSession || st.Context == "" {
		return &exitError{code: 1}
	}
	fmt.Fprintln(a.Stdout, st.Context)
	return nil
}

func (a *App) runInfo(name string, jsonOut bool) error {
	st := a.status()
	var d info.Data

	if name == "" {
		if !st.InSession || st.Context == "" {
			return errors.New(`not in an ostie session; use "ostie info <name>"`)
		}
		d = info.Data{
			Context:     st.Context,
			Env:         envFromEnviron(a.Environ()),
			PasswordSet: st.Password != "",
		}
		if s, err := session.ReadState(st.Dir); err == nil && s.Context == st.Context {
			d.File = s.File
			if stale, err := s.Stale(); err == nil {
				d.Stale = stale
			}
		}
	} else {
		cfg, err := a.config()
		if err != nil {
			return err
		}
		ctx, err := cfg.Get(name)
		if err != nil {
			return err
		}
		l, err := a.load(ctx)
		if err != nil {
			return err
		}
		d = info.Data{
			Context:     ctx.Name,
			File:        ctx.Path,
			Env:         l.Result.Env,
			PasswordSet: st.InSession && st.Password != "",
		}
	}

	if jsonOut {
		return info.JSON(a.Stdout, d)
	}
	home, _ := a.HomeDir()
	if err := info.Text(a.Stdout, d, home); err != nil {
		return err
	}
	if d.Stale {
		a.warn(fmt.Sprintf("file changed since load; %q will reload it", "ostie ctx "+d.Context))
	}
	return nil
}

func (a *App) runExec(patterns, command []string, exitEarly, passwordStdin bool) error {
	cfg, err := a.config()
	if err != nil {
		return err
	}
	contexts, err := cfg.Match(patterns)
	if err != nil {
		return err
	}
	// Load every context first: a broken file aborts before anything runs.
	loaded := make([]*session.Loaded, 0, len(contexts))
	for _, c := range contexts {
		l, err := a.load(c)
		if err != nil {
			return err
		}
		loaded = append(loaded, l)
	}

	var password string
	switch {
	case passwordStdin:
		if isTerminal(a.Stdin) {
			// Reading it here would echo the password on the screen.
			return &usageError{errors.New("--password-stdin needs a pipe or a file on stdin; " +
				"without the flag ostie asks for the password")}
		}
		password, err = readLine(a.Stdin)
		if err != nil {
			return fmt.Errorf("read password from stdin: %w", err)
		}
		if password == "" {
			return errors.New("empty password on stdin")
		}
	case a.Getenv(session.EnvPassword) != "":
		password = a.Getenv(session.EnvPassword)
	default:
		password, err = a.PromptPassword(loaded[0].Result.Env["OS_USERNAME"])
		if errors.Is(err, session.ErrNoTerminal) {
			return errors.New("no password: use --password-stdin or run in a terminal")
		}
		if err != nil {
			return err
		}
	}

	code, err := a.Exec(execx.Options{
		Contexts:  loaded,
		Command:   command,
		Password:  password,
		ExitEarly: exitEarly,
		NullStdin: passwordStdin,
		Environ:   a.Environ(),
		Stdin:     a.Stdin,
		Stdout:    a.Stdout,
		Stderr:    a.Stderr,
	})
	if err != nil {
		return &exitError{code: max(code, 1), err: err}
	}
	if code != 0 {
		return &exitError{code: code}
	}
	return nil
}

// readLine reads the first line of r without the line ending.
func readLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

// envFromEnviron extracts the OS_* variables except OS_PASSWORD.
func envFromEnviron(environ []string) rc.Env {
	env := rc.Env{}
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(k, "OS_") && k != session.EnvPassword {
			env[k] = v
		}
	}
	return env
}

// isTerminal reports whether r is a terminal.
func isTerminal(r io.Reader) bool {
	f, ok := r.(interface{ Fd() uintptr })
	return ok && term.IsTerminal(int(f.Fd()))
}
