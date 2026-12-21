# ostie — specification

Status: **implemented** (MVP, released as 0.1.0)
Document version: 1.1 (2026-12-17)
Repository / Go module: `github.com/coreit-pl/openstack-ostie`
License: GPL-3.0-or-later, Copyright (C) 2026 coreIT.pl (see §11)

## 1. Goal

`ostie` is a tool for working with multiple OpenStack environments, modelled after
[kubie](https://github.com/sbstp/kubie). It replaces manual `source file-openrc.sh`:

- opens a **subshell** with a context (RC file) loaded,
- asks for the password **once per session** — the password is shared by all contexts,
- lets you **switch context** inside the session via a TUI (fuzzy finder) without
  asking for the password again,
- exposes the context name to the prompt (starship or a `PS1` prefix),
- runs commands in one or many contexts (`exec`).

### Assumptions

- Public open-source project on GitHub: `github.com/coreit-pl/openstack-ostie`.
  The binary is called `ostie`; `go install github.com/coreit-pl/openstack-ostie/cmd/ostie@latest`.
- RC files come from Horizon (Identity v3 format, example in §4.1).
- The login (`OS_USERNAME`) and password are the same in all contexts.
- The main consumer is the `openstack` CLI, but since plain `OS_*` variables are
  exported, any tool reading them works.
- Supported shells: **zsh** and **bash**. Platforms: Linux (primary), macOS.
- Implementation language: **Go**, the result is a single static binary.

### Out of MVP scope

- `clouds.yaml` (neither used nor modified),
- keyring / on-disk password cache,
- the fish shell,
- context colours,
- password verification via `openstack token issue`.

## 2. Files and directories

### 2.1 Configuration directory

```
${OSTIE_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/openstack}
```

`OSTIE_DIR` is mainly for tests and unusual setups; a relative value is made absolute.
A relative `XDG_CONFIG_HOME` is ignored, as the XDG Base Directory specification
requires. A missing directory simply means there are no contexts.

### 2.2 Context discovery

- A context is every **regular file or symlink to a file** in the configuration
  directory (non-recursive) whose name matches:
  - `*.rc` → context name = file name without `.rc`,
  - `*-openrc.sh` → context name = file name without `-openrc.sh`.
- Other files (`clouds.yaml`, `secure.yaml`, …), hidden files (`.*`), directories and
  symlinks to directories are ignored silently.
- A matching symlink whose target does not exist → **warning**, the entry is skipped.
- Context names must match `^[A-Za-z0-9][A-Za-z0-9._@+-]*$` — safe in prompts, shell
  completion and generated shell code; names cannot start with `-` (reserved for
  `ostie ctx -`) and cannot contain glob characters. A file with an invalid name →
  **warning**, skipped.
- If two files yield the same context name (e.g. `a.rc` and `a-openrc.sh`), `ostie`
  reports an error naming both files.
- Several contexts may be symlinks to the same file; each is listed under its own name.
- Contexts are sorted alphabetically.

### 2.3 Default context — `default.rc`

| State of `default.rc` | Behaviour |
|---|---|
| symlink to another context file | the default context is the symlink **target**; a `default` entry does **not** appear in the list; the prompt and `current` show the target name (e.g. `prod-waw`) |
| symlink to a file that is not a context (outside the directory, or a file not matching §2.2) | treated as a regular file (context `default`) |
| regular file | a full context named `default`, which is also the default |
| missing | no default context — starting a session opens the TUI |
| broken symlink | error with a clear message |
| directory, or symlink to a directory | error |

- The target is matched first by the link text (relative to the directory, or
  absolute), then by the fully resolved path. If several contexts resolve to the same
  file and none is named directly by the link, the alphabetically first one is used.
- When `default.rc` is a symlink to a context, the name `default` works as an **alias**
  of that context wherever a context name is accepted (`ostie ctx default`,
  `ostie info default`, `ostie exec default -- …`), although it is not listed.
- `default.rc` and `default-openrc.sh` both yield the name `default`: if both exist and
  `default.rc` is not a symlink to `default-openrc.sh`, that is a name conflict (error).

### 2.4 Login consistency

While discovering contexts `ostie` compares `OS_USERNAME` across all files. If they
differ, it prints a **warning** on stderr listing each username with its contexts
(the shared password will probably not work), but does not abort. Contexts without
`OS_USERNAME` and files that fail to parse are skipped by this check (parse errors are
reported when the context is loaded).

## 3. Commands

| Command | Description |
|---|---|
| `ostie` | start a session (outside a session) or alias of `ostie ctx` (inside a session) |
| `ostie ctx [name\|-]` | choose / switch context |
| `ostie current` | name of the current context |
| `ostie info [name] [--json]` | context details |
| `ostie exec <ctx\|pattern>... [-e] [--password-stdin] -- <cmd> [args...]` | command in another context / contexts |
| `ostie completion zsh\|bash` | completion script |
| `ostie version`, `ostie --version` / `-v` | version, copyright and short license notice |
| `ostie help [command]`, `--help` / `-h` | help |

### 3.1 `ostie` (no arguments)

- **Outside a session:**
  - `default.rc` exists → password prompt → session with the default context,
  - no `default.rc` → TUI → password prompt → session with the chosen context.
- **Inside a session:** behaves exactly like `ostie ctx` (nesting = switching).

The order is always **context selection first, then the password** — cancelling the
TUI does not force you to type the password.

### 3.2 `ostie ctx`

| Invocation | Outside a session | Inside a session |
|---|---|---|
| `ostie ctx` | TUI → password → new session | TUI → switch (no password) |
| `ostie ctx <name>` | password → new session | switch immediately |
| `ostie ctx -` | error (no previous context) | go back to the previous context |

- Unknown name → error listing available contexts, exit code 1.
- Cancelling the TUI (Esc / Ctrl+C) → nothing changes, exit code 130.
- Switching to the already active context → variables are reloaded from the file
  (useful after editing the RC file).

### 3.3 `ostie current`

- Inside a session: prints `$OSTIE_CONTEXT`, exit code 0.
- Outside a session: prints nothing, exit code 1.

### 3.4 `ostie info`

- `ostie info` (inside a session) — details of the **current** context read from the
  **environment** (describes the actual state of the shell).
- `ostie info <name>` — details of any context read **from the file**, without
  switching; works outside a session too.
- `ostie info` outside a session without a name — error, exit code 1.

Text format:

```
Context:   prod-waw
File:      ~/.config/openstack/prod-waw.rc
Auth URL:  https://apiserver
Project:   masked (1234567890)
Domain:    user=Default, project=default
User:      jan.kowalski
Region:    krk
Interface: public
Password:  set
```

- The password is **never** displayed — only `set` / `not set`
  (always `not set` for `info <name>` outside a session).
- Empty or absent fields are omitted; other `OS_*` variables not in the list above are
  printed at the end as `OS_X: value`.
- **Stale environment:** if the RC file of the current context changed since it was
  loaded (comparison of the SHA-256 sum stored in the session directory), `info` prints
  a warning: `file changed since load — "ostie ctx <name>" will reload it`.
- `--json` — the same data as a JSON object (keys = `OS_*` variable names plus
  `context`, `file`, `password_set`, `stale`).

The same rendering function is used for the TUI preview pane (§6).

### 3.5 `ostie exec`

```
ostie exec <ctx|pattern> [<ctx|pattern>...] [-e|--exit-early] [--password-stdin] -- <cmd> [args...]
```

- Runs `<cmd>` directly (no shell) with the environment: current environment
  **minus all `OS_*`**, **plus** the context variables, **plus** `OS_PASSWORD`.
  Does not change the context of the current session.
- Also sets `OSTIE_CONTEXT=<name>` for the command and removes `OSTIE_SHELL_PID`.
  Other session variables (`OSTIE_SESSION_DIR`, …) are passed through unchanged;
  `ostie ctx` run by the command therefore counts as a nested shell (§5.5) and cannot
  change the session. (Removing `OSTIE_SHELL_PID` matters with a single context: the
  command keeps `ostie`'s PID, so its parent is the session shell itself.)
- All matched contexts are loaded before anything runs: a context that fails to parse
  aborts with exit code 1. The command is resolved in `$PATH` once, up front: not
  found → `ostie: <cmd>: command not found`, exit code **127**; found but cannot be
  executed → exit code **126** (shell conventions).
- Arguments before `--` are context names or glob patterns (`*`, `?`, `[...]`,
  `path.Match` against the context name). The resulting list is de-duplicated and
  sorted. A pattern with no matches → error, exit code 1.
- Missing `--` or missing command → usage error, exit code 2.

**Single context:** the `ostie` process is replaced by the command (`execve`) —
signals and the exit code belong directly to the command.

**Multiple contexts:**
- contexts run **sequentially**,
- each is preceded by a header on **stderr**: `==> <name>`,
- by default all run; `ostie` exits 0 if all succeeded, otherwise with the code of the
  last failed command,
- `-e` / `--exit-early` — stop after the first non-zero exit code (that code is returned),
- Ctrl+C (and Ctrl+\\) interrupts the current command and the **whole** loop (exit
  code 130, or 131). The terminal sends these signals to the whole foreground process
  group, so the command already receives them and `ostie` does **not** forward them; it
  only stops the loop, also when the signal arrives between two commands. A SIGINT sent
  to `ostie` alone (`kill -INT <pid>`, `timeout -s INT`) therefore does not interrupt
  the running command: the loop ends after it. SIGTERM/SIGHUP received by `ostie` are
  forwarded to the running command and also end the loop (128+N). A command killed by
  SIGINT or SIGQUIT is treated as interrupted by the user and also ends the loop (the
  usual convention, as in shell loops; it also covers the moment before `ostie`'s own
  copy of the signal is delivered). A command killed by another signal on its own (not
  via `ostie`) only counts as a failure (128+N) and the loop continues,
- with multiple contexts the commands share stdin (the first one may consume it).

**Password source** (first match wins):

1. `--password-stdin` — first line of stdin (without the trailing `\n`/`\r\n`);
   the command then gets `/dev/null` as stdin. An empty first line → error. If stdin is
   a terminal → usage error (exit code 2): the typed password would be echoed; without
   the flag `ostie` asks for it with echo off.
2. `OS_PASSWORD` present in the environment (inside an ostie session — always;
   outside — if someone set it, e.g. in CI).
3. Interactive prompt on **`/dev/tty`** (not stdin — pipes to the command work normally).
4. No terminal → error `no password: use --password-stdin or run in a terminal`,
   exit code 1.

There is deliberately **no** `--password <password>` flag (leaks via `ps` and shell
history).

Documentation note: `exec` runs a program, not a shell alias or function — for those
use `-- zsh -c '...'`.

### 3.6 `ostie completion`

Generates a completion script for zsh or bash. Commands, flags and context names
(dynamically, from the configuration directory) for `ctx`, `info`, `exec` are completed.

## 4. RC file parser

The RC file is **never executed**. The parser reads it line by line and matches known
patterns. Even a modified or malicious file cannot run any code.

### 4.1 Reference format (Horizon, Identity v3)

```bash
#!/usr/bin/env bash
# (comments)
export OS_AUTH_URL=https://apiserver
export OS_PROJECT_ID=1234567890
export OS_PROJECT_NAME="masked"
export OS_USER_DOMAIN_NAME="Default"
if [ -z "$OS_USER_DOMAIN_NAME" ]; then unset OS_USER_DOMAIN_NAME; fi
export OS_PROJECT_DOMAIN_ID="default"
if [ -z "$OS_PROJECT_DOMAIN_ID" ]; then unset OS_PROJECT_DOMAIN_ID; fi
unset OS_TENANT_ID
unset OS_TENANT_NAME
export OS_USERNAME="jan.kowalski"
echo "Please enter your OpenStack Password for project $OS_PROJECT_NAME as user $OS_USERNAME: "
read -sr OS_PASSWORD_INPUT
export OS_PASSWORD=$OS_PASSWORD_INPUT
export OS_REGION_NAME="krk"
if [ -z "$OS_REGION_NAME" ]; then unset OS_REGION_NAME; fi
export OS_INTERFACE=public
export OS_IDENTITY_API_VERSION=3
```

### 4.2 Rules

Before matching: strip a UTF-8 BOM (first line only), `\r` at the end of the line (CRLF)
and surrounding whitespace.

| # | Pattern | Action |
|---|---|---|
| 1 | empty line, comment `#…` (including shebang) | skip |
| 2 | any line containing `OS_PASSWORD` | **always skip** (including a hard-coded password) |
| 3 | `export OS_X=value` | accept |
| 4 | `export OS_X="value"` | accept; `\"` and `\\` supported inside |
| 5 | `export OS_X='value'` | accept literally |
| 6 | `if [ -z "$OS_X" ]; then unset OS_X; fi` | skip (rule 11 implements this generally) |
| 7 | `unset OS_X [OS_Y…]` | skip (all `OS_*` are cleared on load anyway) |
| 8 | `echo …`, `read …` | skip |
| 9 | value containing `$` or `` ` `` (except rule 2) | **error** with line number — nothing is expanded or executed |
| 10 | `export X=…` where `X` does not start with `OS_` | warning, variable ignored |
| 11 | `OS_*` variable with an empty value | not exported |
| 12 | any other line | warning with line number, loading continues |
| 13 | the same variable defined more than once | the last definition wins (a later empty definition removes the variable) |
| 14 | unsupported syntax in an `OS_*` value: unterminated quote, text after the value other than a whitespace-separated `#` comment (e.g. `"a"b`, `a b`, `a; cmd`), or `" ' \ ; & \| < > ( ) { }` in an unquoted value | **error** with line number |

Warnings go to stderr in the format `ostie: warning: <file>:<line>: <description>`.
An error (rules 9 and 14) prevents the given context from loading. Lines are matched
in the order: rule 1, 2, 8, 7, 6, 3–5/10. Consequently a plain assignment without
`export` (`OS_X=value`) falls under rule 12 (warning), and an `export` of a non-`OS_*`
variable is ignored with a warning even if its value would violate rule 9.

The variable name must match `^[A-Za-z_][A-Za-z0-9_]*$`.

## 5. Session

### 5.1 Session start

1. Choose the context (default / argument / TUI) and parse the file.
2. Password prompt on `/dev/tty` without echo:
   `OpenStack password for <OS_USERNAME>: ` (without the login if `OS_USERNAME` is absent).
   Empty password → ask again; Ctrl+C, or Ctrl+D on an empty line → exit, code 130;
   no terminal → error. The terminal is put in **raw mode** for the prompt (rather than
   only disabling echo), so Ctrl+C arrives as input and the terminal is always restored
   instead of the process being killed with echo off. Backspace (UTF-8 aware) and
   Ctrl+U (clear line) work; arrow keys and other escape sequences are ignored.
3. Create the session directory (mode `0700`) with an unpredictable name
   (`os.MkdirTemp`, safe in a shared `/tmp`): `<base>/ostie-<pid>-<random>/`, where
   `<base>` is `$XDG_RUNTIME_DIR` if it is an absolute path to an existing directory,
   otherwise the system temporary directory (`$TMPDIR`, else `/tmp`).
4. Generate the shell startup files (§5.3).
5. Start the shell from `$SHELL` (zsh or bash; anything else → error) as a child
   process; `ostie` waits for it to exit.
6. While the shell runs, `ostie` ignores SIGINT and SIGQUIT (they belong to the shell)
   and forwards SIGTERM and SIGHUP to it.
7. On exit: remove the session directory (also after a forwarded signal or a failed
   start) and exit with the shell's exit code (128+N if it was killed by signal N).

**Shell environment:** the parent's environment **minus all `OS_*`** and minus session
variables possibly inherited from an outer session (`OSTIE_SESSION_DIR`,
`OSTIE_SHELL_PID`, `OSTIE_CONTEXT`, `OSTIE_PREV_CONTEXT`, `OSTIE_ORIG_ZDOTDIR`; user
settings like `OSTIE_DIR` and `OSTIE_NO_PROMPT` are kept), plus the context variables,
plus `OS_PASSWORD`, plus the session variables (§5.2). The password is
passed **only through the process environment** — it never ends up in any file.

### 5.2 Session variables

| Variable | Meaning |
|---|---|
| `OSTIE_SESSION_DIR` | session directory; its presence = "we are in a session" |
| `OSTIE_SHELL_PID` | PID of the session shell, exported by the startup file (detecting a nested shell, §5.5) |
| `OSTIE_CONTEXT` | name of the current context |
| `OSTIE_PREV_CONTEXT` | name of the previous context (for `ctx -`); empty at start |

The session directory contains:

| File | Contents |
|---|---|
| `zsh/.zshenv`, `zsh/.zshrc` or `bashrc` | shell startup files |
| `env` | temporary context switch file (§5.4), removed after being sourced |
| `state.json` | context name, file path and SHA-256 sum at load time |

### 5.3 Startup files

Templates embedded in the binary (`embed` + `text/template`, `internal/shell/templates/`),
written with mode `0600`. Each starts with a "generated by ostie" header.

**Shell detection:** by the base name of `$SHELL`: `bash`/`bash-*` → bash,
`zsh`/`zsh-*` → zsh; anything else (or `$SHELL` unset) → error.

**Environment adjustments** on top of §5.1: `STARSHIP_SHELL` is removed, because a value
inherited from the parent shell would make the startup files believe that starship
manages the prompt even when the user's rc does not initialise it in this shell.

**bash** — started as `bash --rcfile <session>/bashrc -i`. As with a plain `bash`, the
system file (`/etc/bash.bashrc` on Debian/Ubuntu) is still read by bash itself. The
generated file:
1. sources `~/.bashrc` (if it exists),
2. defines the `ostie` function and exports `OSTIE_SHELL_PID=$$` (§5.4),
3. defines the prompt hook `_ostie_prompt` and appends it as the **last** command of
   `PROMPT_COMMAND`; if `PROMPT_COMMAND` is an array (bash 5.1+), as its last element.

Only `~/.bashrc` is read (as for any interactive non-login bash): settings kept only in
`~/.bash_profile` (common on macOS) are not loaded in the session. Reading
`~/.bash_profile` is deliberately avoided, as it usually also runs login-time actions;
users with such a setup should move the interactive settings to `~/.bashrc` and source it
from `~/.bash_profile`.

**zsh** — started as `zsh -i` with `ZDOTDIR=<session>/zsh`; the original `ZDOTDIR` is
passed in `OSTIE_ORIG_ZDOTDIR` only if it was set (otherwise `OSTIE_ORIG_ZDOTDIR` is
removed from the environment).
1. `.zshenv` temporarily restores the original `ZDOTDIR` (or unsets it), sources
   `${ZDOTDIR:-$HOME}/.zshenv`, remembers a `ZDOTDIR` **set by the user's `.zshenv`**
   (common `ZDOTDIR=~/.config/zsh` setups) in `OSTIE_ORIG_ZDOTDIR`, and points
   `ZDOTDIR` back at the session directory so that zsh reads ostie's `.zshrc`.
2. `.zshrc` restores the user's `ZDOTDIR` (or unsets it) and removes
   `OSTIE_ORIG_ZDOTDIR` — oh-my-zsh, `compinit` and history rely on `ZDOTDIR` — then
   sources `${ZDOTDIR:-$HOME}/.zshrc`, defines the `ostie` function, exports
   `OSTIE_SHELL_PID=$$` and registers `_ostie_prompt` as the **last** `precmd` hook
   (`add-zsh-hook`).
3. `HISTFILE` is not changed — history goes to the user's normal file.

**Prompt hook** (`_ostie_prompt`, both shells): on every prompt it removes the prefix it
added previously (if still present) and prepends `(os:<OSTIE_CONTEXT>) ` to
`PS1`/`PROMPT`. Running last means themes that rebuild the prompt on every prompt do not
drop the prefix, and a context switch updates it on the next prompt. No `PROMPT_SUBST`
is needed (the user's options are not touched); context names cannot contain prompt
metacharacters (§2.2). The hook preserves `$?`, so prompts showing the last exit status
keep working. It does nothing when `STARSHIP_SHELL` is set (starship was initialised by
the user's rc — configure its `env_var` module, see [README.md](README.md#prompt)) or
when `OSTIE_NO_PROMPT` is set.

### 5.4 Switching context inside a session

A child process cannot change the shell's environment, so inside a session `ostie` is
a **shell function** defined in the startup files:

```sh
unalias ostie 2>/dev/null
ostie() {
  command '/absolute/path/to/ostie' "$@"
  local _ostie_rc=$?
  if [ -n "${OSTIE_SESSION_DIR:-}" ] && [ -f "$OSTIE_SESSION_DIR/env" ]; then
    . "$OSTIE_SESSION_DIR/env"
    command rm -f "$OSTIE_SESSION_DIR/env"
  fi
  return $_ostie_rc
}
```

- The function calls the binary by the **absolute path** of the running executable
  (`os.Executable()`), so it works even if `ostie` was started by path and is not in
  `$PATH`.
- `unalias` first: a user alias named `ostie` would otherwise break the function
  definition.
- The exit code of the binary is preserved.

On switch the binary:
1. chooses and parses the new context,
2. writes `env`: `unset` of every `OS_*` variable present in its own environment
   **except `OS_PASSWORD`**, then `export` of the new context's variables and of
   `OSTIE_PREV_CONTEXT` and `OSTIE_CONTEXT`. Values are single-quoted
   (`'` → `'\''`); the parser guarantees there is no `$` or `` ` ``.
   The binary sees the shell's **exported** variables only; non-exported `OS_*` shell
   variables are not cleared (they are not visible to `openstack` either).
3. writes `env` **atomically** (temporary file + rename in the session directory), so
   the shell never sources a partial file,
4. updates `state.json` (also atomically); if that fails, `env` is removed again and
   the switch is withdrawn, so the state always matches what the shell loads.

The RC file is read once per load; the SHA-256 in `state.json` is computed from the same
bytes that were parsed.

The change takes effect immediately, also within one line:
`ostie ctx prod && openstack server list`.

### 5.5 Nested shell

If another shell (`zsh`, `bash`) was started manually inside a session, the `ostie`
function does not exist there, while `OSTIE_SESSION_DIR` is inherited. The binary
detects this by comparing `getppid()` with `OSTIE_SHELL_PID`:

- equal → normal switch (§5.4),
- different → behave as **outside a session** (new, nested session), but take the
  password from `OS_PASSWORD` without prompting.

The same applies when the function runs in a subshell (e.g. `ostie ctx x | cat` in bash,
or `( ostie ctx x )`): a switch there could not affect the interactive shell anyway.
`OSTIE_SESSION_DIR` pointing to a directory that no longer exists counts as **not** in a
session.

`exec`, `current` and `info` do not need the function and work in both cases.

## 6. TUI

- Library: `github.com/ktr0731/go-fuzzyfinder` (tcell) — works without fzf installed.
- Layout as in fzf: prompt `context> ` at the bottom, header
  `Select an OpenStack context (Enter: switch, Esc: cancel)`, the list above it in
  alphabetical order growing upwards, preview pane on the right.
- Items: context names; the current context is marked with `*`, the default context
  with a ` (default)` suffix (so typing "def" finds it).
- Cursor: on the current context if there is one (Enter reloads it), otherwise on the
  first item.
- Fuzzy search (smart case), Enter selects, Esc / Ctrl+C / Ctrl+D cancel (exit code
  130, nothing changes).
- Preview pane: `info` of the highlighted context rendered from its file, without the
  password line; parser warnings are listed below it, and a file that fails to parse
  shows the error instead. Previews are computed once per selector run.
- The interface is drawn on `/dev/tty`. Without a terminal → error suggesting
  `ostie ctx <name>` with the list of available contexts (exit code 1).
- If there is exactly one context — it is chosen without the TUI.
- No contexts → error explaining where to put RC files.

## 7. Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | error (unknown context, parser error, no password, …) |
| 2 | usage error (flags, arguments) |
| 126 | `exec`: the command was found but could not be executed |
| 127 | `exec`: command not found |
| 130 | cancelled by the user (Esc/Ctrl+C in the TUI or at the password prompt) |
| other | propagated exit code of the session shell or the `exec` command |

Errors are printed to stderr as `ostie: <message>`; usage errors add
`Run 'ostie --help' for usage.`. A non-zero exit code propagated from the session shell
prints nothing.

## 8. Security

- Password: read from `/dev/tty` without echo, kept only in memory and in the
  environment of session processes; never written to files, logs or arguments.
- A process environment is visible in `/proc/<pid>/environ` only to its owner and
  root — an acceptable trade-off.
- RC files are not executed (§4).
- Session directory `0700`, files `0600`.

## 9. Project layout

```
cmd/ostie/main.go
internal/config/    # configuration directory, context discovery, default.rc
internal/rc/        # RC file parser
internal/session/   # session directory, starting the shell, cleanup, signals, state.json
internal/shell/     # zsh/bash startup file templates, env file generation
internal/picker/    # TUI
internal/info/      # info rendering (text/JSON)
internal/execx/     # ostie exec
internal/version/   # Version, Commit, Date — set via -ldflags at build time
```

Test fixtures live next to the tests, in each package's `testdata/` directory
(e.g. `internal/rc/testdata/horizon-v3-openrc.sh`).

Dependencies: `github.com/spf13/cobra` (CLI + completion), `golang.org/x/term`
(password), `github.com/ktr0731/go-fuzzyfinder` (TUI).

Code identifiers (variables, functions, types), comments, documentation and program
messages are in English. The README has a Polish translation (`README.pl.md`).

## 10. Tests (MVP minimum)

**Parser:**
- the reference file from §4.1 → expected set of variables,
- empty region → variable omitted,
- single and double quotes, escaping inside double quotes,
- `$` or `` ` `` in a value → error with line number,
- hard-coded password → skipped,
- unknown line → warning,
- CRLF,
- non-`OS_*` variable → warning.

**Context discovery:**
- `*.rc` and `*-openrc.sh`, other files ignored,
- name conflict,
- `default.rc`: symlink, regular file, missing, broken symlink,
- different `OS_USERNAME` → warning.

**Shell/session:**
- generating the `env` file (unset + export, quoting),
- pattern matching in `exec`,
- integration test (zsh and bash, if available): start a session with the password
  supplied by the test, `ostie ctx <other>` inside the session, check `OS_*` and that
  `OS_PASSWORD` is preserved.

## 11. License and copyright

- License: **GPL-3.0-or-later**; full text in `LICENSE` (verbatim, unmodified).
- Copyright holder: **coreIT.pl**.
- Every source file starts with:

  ```go
  // SPDX-License-Identifier: GPL-3.0-or-later
  // Copyright (C) 2026 coreIT.pl
  ```

  (shell templates and other text files: the same two lines as `#` comments).
- `ostie version` prints, besides the version (`ostie <version> (<commit>, <date>)`;
  without ldflags the version comes from Go build info — the module version set by
  `go install …@vX.Y.Z`, or for a local build in a git checkout the pseudo-version and
  VCS revision/time stamped by Go (e.g. `v0.0.0-20261217191759-11abe913be25+dirty`) —
  and falls back to `dev`):

  ```
  Copyright (C) 2026 coreIT.pl
  License GPL-3.0-or-later <https://www.gnu.org/licenses/gpl-3.0.html>
  This is free software; there is NO WARRANTY, to the extent permitted by law.
  ```

- Trademarks: the names "ostie" and "coreIT.pl" are not licensed (GPL-3.0 §7(e));
  see README, section *Trademarks*.
- Dependencies must be GPL-3.0-compatible. Current: github.com/spf13/cobra —
  Apache-2.0, github.com/spf13/pflag — BSD-3-Clause, golang.org/x/term and
  golang.org/x/sys — BSD-3-Clause (github.com/inconshreveable/mousetrap — Apache-2.0 —
  is a Windows-only transitive dependency of cobra, not linked into Linux/macOS builds);
  github.com/ktr0731/go-fuzzyfinder — MIT, with its dependencies
  github.com/gdamore/tcell/v2 and github.com/gdamore/encoding — Apache-2.0 (no NOTICE
  files to redistribute), github.com/nsf/termbox-go,
  github.com/mattn/go-runewidth, github.com/rivo/uniseg,
  github.com/lucasb-eyer/go-colorful, github.com/ktr0731/go-ansisgr — MIT,
  github.com/pkg/errors — BSD-2-Clause, golang.org/x/text — BSD-3-Clause.
  GPL-2.0-only code must not be added (incompatible with
  Apache-2.0 dependencies).
- External contributions: no CLA for now. If dual licensing (GPL + commercial) is ever
  considered, a CLA must be introduced before accepting contributions whose authors
  would otherwise have to be asked for relicensing consent.

## 12. Releases and distribution

- Versioning: Semantic Versioning, git tags `vX.Y.Z`; tags with a pre-release suffix
  (`v1.0.0-rc.1`) are published as GitHub pre-releases.
- Build and publishing: GoReleaser v2 (`.goreleaser.yaml`), run by GitHub Actions
  (`.github/workflows/release.yml`) on tag push; `go test ./...` must pass first.
- Targets: `linux` and `darwin`, `amd64` and `arm64`; `CGO_ENABLED=0`, `-trimpath`,
  reproducible timestamps (`mod_timestamp` = commit time).
- Artifacts: `ostie_<version>_<os>_<arch>.tar.gz` containing `ostie`, `LICENSE`,
  `README.md`, `README.pl.md`; `checksums.txt` (SHA-256).
- Version metadata injected with
  `-X github.com/coreit-pl/openstack-ostie/internal/version.{Version,Commit,Date}`.
- Also installable with
  `go install github.com/coreit-pl/openstack-ostie/cmd/ostie@latest`
  (version is then reported from Go build info when ldflags are absent).
- Out of MVP scope: Homebrew tap, Linux packages (deb/rpm), artifact signing
  (cosign) and SBOM — GoReleaser supports all of them when needed.
