# ostie

**English** | [Polski](README.pl.md)

A [kubie](https://github.com/sbstp/kubie)-style context switcher for OpenStack.

Instead of `source project-openrc.sh` and typing the password on every switch:

```console
$ ostie
OpenStack password for jan.kowalski: ********
(os:prod-waw) $ openstack server list
(os:prod-waw) $ ostie ctx            # TUI with the list of contexts, no password prompt
(os:dev-krk) $ ostie exec 'prod-*' -- openstack quota show
(os:dev-krk) $ exit                  # end of session — the password goes away with it
```

> **Status:** early release (0.x). Everything described here works, but commands, flags
> and output may still change before 1.0.0 — check the
> [release notes](https://github.com/coreit-pl/openstack-ostie/releases) when upgrading.
> Full behaviour specification: [SPEC.md](SPEC.md).

## How it works

- `ostie` opens a **subshell** (zsh or bash, according to `$SHELL`) with the `OS_*`
  variables loaded from the selected RC file.
- It asks for the password **once per session** — the password is assumed to be the
  same for all environments. It lives only in the session environment and is never
  written to disk.
- Inside the session `ostie ctx` switches context: it clears all `OS_*` variables
  (except the password) and loads the new ones.
- RC files are **parsed, not executed** — Horizon's password prompt (`read -sr`) is
  skipped and the file cannot run any code.

## Installation

### Requirements

- Linux or macOS,
- zsh or bash,
- the `openstack` CLI (or other tools reading `OS_*` variables),
- to build from source: Go 1.26+.

fzf is **not** required — the TUI is built in.

### Prebuilt binaries (recommended)

Download the archive for your platform (Linux/macOS, amd64/arm64) from
[GitHub Releases](https://github.com/coreit-pl/openstack-ostie/releases), verify it and
install the binary:

```sh
VERSION=0.1.0            # pick the latest release
OS=linux                 # or darwin
ARCH=amd64               # or arm64
BASE=https://github.com/coreit-pl/openstack-ostie/releases/download/v${VERSION}
curl -LO "${BASE}/ostie_${VERSION}_${OS}_${ARCH}.tar.gz"
curl -LO "${BASE}/checksums.txt"
sha256sum --check --ignore-missing checksums.txt   # macOS: shasum -a 256 --check --ignore-missing checksums.txt
tar -xzf "ostie_${VERSION}_${OS}_${ARCH}.tar.gz" ostie
install -m 0755 ostie ~/.local/bin/                # or any other directory in $PATH
```

### From source

```sh
git clone https://github.com/coreit-pl/openstack-ostie.git
cd openstack-ostie
go build -o ostie ./cmd/ostie
install -m 0755 ostie ~/.local/bin/    # or any other directory in $PATH
```

### With `go install`

```sh
go install github.com/coreit-pl/openstack-ostie/cmd/ostie@latest
```

The binary is installed to `$(go env GOPATH)/bin` (make sure it is in `$PATH`).

### Shell completion (optional)

zsh — in `~/.zshrc`:

```zsh
source <(ostie completion zsh)
```

bash — in `~/.bashrc`:

```bash
source <(ostie completion bash)
```

## Configuration

### RC files

Download the RC file from Horizon (*Project → API Access → Download OpenStack RC File*)
and put it in `~/.config/openstack/`:

```
~/.config/openstack/
├── clouds.yaml          # ignored by ostie
├── prod-waw.rc
├── dev-krk.rc
├── masked-openrc.sh     # the name straight from Horizon works too → context "masked"
└── default.rc -> prod-waw.rc
```

- Context name = file name without `.rc` or `-openrc.sh`. Allowed characters: letters,
  digits and `. _ @ + -` (the name must start with a letter or digit); other files are
  skipped with a warning.
- Horizon does not put the region in the file name — if you have the same project in
  several regions, name the files yourself, e.g. `project-waw.rc`, `project-krk.rc`.
- The directory can be changed with the `OSTIE_DIR` variable.

### Default context

`default.rc` is the context used by `ostie` without arguments. Most convenient as a
symlink:

```sh
ln -sf prod-waw.rc ~/.config/openstack/default.rc
```

Without `default.rc` every `ostie` run starts with choosing a context in the TUI.

### Prompt

By default `ostie` adds a `(os:<context>)` prefix to the prompt. To disable:
`export OSTIE_NO_PROMPT=1`.

**Starship** — `ostie` does not touch a prompt managed by starship. Add to
`~/.config/starship.toml`:

```toml
[env_var.OSTIE_CONTEXT]
format = "[☁ $env_value]($style) "
style = "bold blue"
```

The module only shows up inside an ostie session. (Starship's built-in `openstack`
module reads `clouds.yaml`/`OS_CLOUD`, so it is of no use here.)

Other prompts can use the `OSTIE_CONTEXT` variable or the `ostie current` command.

## Usage

### Session

```sh
ostie                 # session with default.rc (or the TUI when it is missing)
ostie ctx             # outside a session: choose in the TUI and start a new session
ostie ctx dev-krk     # outside a session: new session directly in dev-krk
exit                  # end the session
```

bash reads `~/.bashrc` in the session, not `~/.bash_profile`. If your settings live only
in `~/.bash_profile` (common on macOS), move them to `~/.bashrc` and add
`[ -f ~/.bashrc ] && . ~/.bashrc` to `~/.bash_profile`.

### Switching inside a session

```sh
ostie ctx             # TUI with a preview of context details
ostie ctx dev-krk     # switch without the TUI
ostie ctx -           # go back to the previous context
ostie                 # inside a session works the same as "ostie ctx"
```

The switch takes effect immediately, also within one command line:
`ostie ctx prod-waw && openstack server list`.

### Context information

```sh
ostie current         # name of the current context (exit code 1 outside a session)
ostie info            # details of the current context
ostie info dev-krk    # details of another context, without switching
ostie info --json
```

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

The password is never displayed. If the RC file changed since it was loaded, `info`
says so — `ostie ctx <name>` reloads the context.

### Commands in other contexts — `exec`

```sh
ostie exec prod-waw -- openstack server list
ostie exec 'prod-*' -- openstack quota show        # multiple contexts (glob pattern)
ostie exec '*' -e -- openstack token issue         # -e: stop at the first failure
```

- Quote patterns, otherwise the shell expands them.
- With multiple contexts each output is preceded by a `==> <name>` header (on stderr).
- `exec` runs a program, not a shell alias or function — if needed:
  `ostie exec prod-waw -- zsh -c 'my_alias'`.
- `exec` does not change the context of the current session.
- Exit code: that of the command (with several contexts: 0 if all succeeded, otherwise
  that of the last failing one); 127 if the command is not found, 126 if it cannot be
  run; Ctrl+C in the terminal stops the whole loop.

**Where `exec` gets the password from** (in this order):

1. `--password-stdin` — the first line of standard input,
   e.g. `pass show openstack | ostie exec prod-waw --password-stdin -- openstack server list`
   (stdin must be a pipe or a file, not the terminal),
2. `OS_PASSWORD` from the environment — always set inside an ostie session,
3. a prompt in the terminal,
4. no terminal (cron, CI) → error.

## Security

- The password never ends up in files, shell history or process arguments.
- Session environment variables are visible only to your user and root.
- RC files are not executed; values containing `$` or `` ` `` are rejected.

## License

Copyright (C) 2026 coreIT.pl

This program is free software: you can redistribute it and/or modify it under the
terms of the GNU General Public License as published by the Free Software Foundation,
either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but **WITHOUT ANY
WARRANTY**; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A
PARTICULAR PURPOSE. See the GNU General Public License for more details.

The full license text is in [LICENSE](LICENSE). SPDX identifier: `GPL-3.0-or-later`.

### Trademarks

The names "ostie" and "coreIT.pl", and any associated logos, identify the project and
its author and are **not** licensed under the GPL. Pursuant to section 7(e) of the
GPL-3.0, no rights are granted under trademark law to use these names or logos.
You are free to fork and redistribute the code under the GPL, but a modified version
distributed to others must use a different name and must not suggest that it is
endorsed by or affiliated with coreIT.pl. Referring to the original project by name
(e.g. "based on ostie") is fine.

## Development

```sh
go test ./...
go build ./cmd/ostie
```

### Releasing

Releases are built by [GoReleaser](https://goreleaser.com) in GitHub Actions
(`.github/workflows/release.yml`) when a version tag is pushed:

```sh
git tag -a v0.1.0 -m "v0.1.0"
git push origin v0.1.0
```

Tags follow [Semantic Versioning](https://semver.org); tags with a suffix
(e.g. `v1.0.0-rc.1`) are published as pre-releases. To test the release build locally
without publishing anything:

```sh
goreleaser release --snapshot --clean   # artifacts in dist/
```

Specification and design decisions: [SPEC.md](SPEC.md).

Conventions: code, comments, documentation and program messages are in English.
The README also has a Polish translation ([README.pl.md](README.pl.md)) — keep it in
sync when changing this file.
