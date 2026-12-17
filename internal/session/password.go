// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"golang.org/x/term"
)

// ErrCancelled is returned when the user cancels a prompt (Ctrl+C, or Ctrl+D
// on an empty line).
var ErrCancelled = errors.New("cancelled")

// ErrNoTerminal is returned when there is no terminal to prompt on.
var ErrNoTerminal = errors.New("no terminal available")

// PromptPassword asks for the OpenStack password on /dev/tty without echo.
// user, if not empty, is shown in the prompt. An empty password is asked
// for again.
func PromptPassword(user string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", ErrNoTerminal
	}
	defer tty.Close()

	fd := int(tty.Fd())
	if !term.IsTerminal(fd) {
		return "", ErrNoTerminal
	}
	makeRaw := func() (func(), error) {
		st, err := term.MakeRaw(fd)
		if err != nil {
			return nil, err
		}
		return func() { _ = term.Restore(fd, st) }, nil
	}
	return promptPassword(tty, makeRaw, user)
}

// promptPassword implements PromptPassword on an arbitrary terminal.
// makeRaw switches the terminal to raw mode and returns a function that
// restores it.
func promptPassword(tty io.ReadWriter, makeRaw func() (func(), error), user string) (string, error) {
	prompt := "OpenStack password: "
	if user != "" {
		prompt = fmt.Sprintf("OpenStack password for %s: ", user)
	}
	for {
		fmt.Fprint(tty, prompt)
		restore, err := makeRaw()
		if err != nil {
			return "", err
		}
		pw, err := readPassword(tty)
		restore()
		fmt.Fprint(tty, "\n")
		if err != nil {
			return "", err
		}
		if pw != "" {
			return pw, nil
		}
	}
}

// readPassword reads one line from a terminal in raw mode. Raw mode is used
// (rather than just disabling echo) so that Ctrl+C arrives as a byte and the
// terminal can always be restored, instead of the process being killed with
// echo turned off.
func readPassword(r io.Reader) (string, error) {
	const (
		ctrlC     = 0x03
		ctrlD     = 0x04
		backspace = 0x08
		ctrlU     = 0x15
		esc       = 0x1b
		del       = 0x7f
	)

	var buf []byte
	b := make([]byte, 1)
	// Escape sequences (arrow keys etc.) are skipped: 0 = none, 1 = after
	// ESC, 2 = inside a CSI/SS3 sequence.
	escState := 0
	for {
		n, err := r.Read(b)
		if n == 0 {
			if err == io.EOF {
				if len(buf) == 0 {
					return "", ErrCancelled
				}
				return string(buf), nil
			}
			if err != nil {
				return "", err
			}
			continue
		}
		c := b[0]

		switch escState {
		case 1:
			if c == '[' || c == 'O' {
				escState = 2
			} else {
				escState = 0
			}
			continue
		case 2:
			if c >= 0x40 && c <= 0x7e {
				escState = 0
			}
			continue
		}

		switch {
		case c == '\r' || c == '\n':
			return string(buf), nil
		case c == ctrlC:
			return "", ErrCancelled
		case c == ctrlD:
			if len(buf) == 0 {
				return "", ErrCancelled
			}
		case c == del || c == backspace:
			if len(buf) > 0 {
				_, size := utf8.DecodeLastRune(buf)
				buf = buf[:len(buf)-size]
			}
		case c == ctrlU:
			buf = buf[:0]
		case c == esc:
			escState = 1
		case c < 0x20:
			// Other control characters are ignored.
		default:
			buf = append(buf, c)
		}
	}
}
