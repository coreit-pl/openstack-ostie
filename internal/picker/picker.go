// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package picker implements the interactive context selection (TUI).
package picker

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ktr0731/go-fuzzyfinder"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/info"
	"github.com/coreit-pl/openstack-ostie/internal/rc"
	"github.com/coreit-pl/openstack-ostie/internal/session"
)

// model is what the selector shows: one item per context, the preselected
// item and a preview of each context.
type model struct {
	contexts  []config.Context
	items     []string
	preselect int // index of the current context, -1 if none
	home      string
	previews  map[int]string
}

func newModel(cfg *config.Config, current, home string) *model {
	m := &model{contexts: cfg.Contexts, preselect: -1, home: home, previews: map[int]string{}}
	for i, c := range cfg.Contexts {
		marker := "  "
		if c.Name == current {
			marker = "* "
			m.preselect = i
		}
		item := marker + c.Name
		if c.Name == cfg.Default {
			item += " (default)"
		}
		m.items = append(m.items, item)
	}
	return m
}

// preview renders the details of context i from its file. Results are
// cached, as the preview is redrawn whenever the cursor moves.
func (m *model) preview(i int) string {
	if i < 0 || i >= len(m.contexts) {
		return ""
	}
	if p, ok := m.previews[i]; ok {
		return p
	}
	c := m.contexts[i]
	var b strings.Builder
	res, err := rc.ParseFile(c.Path)
	if err != nil {
		fmt.Fprintf(&b, "Context:   %s\n\nCannot load this context:\n%v\n", c.Name, err)
	} else {
		_ = info.Text(&b, info.Data{Context: c.Name, File: c.Path, Env: res.Env, OmitPassword: true}, m.home)
		for _, w := range res.Warnings {
			fmt.Fprintf(&b, "\nwarning: line %d: %s", w.Line, w.Msg)
		}
	}
	m.previews[i] = b.String()
	return m.previews[i]
}

// finder runs the interactive selection and returns the chosen index.
type finder func(m *model) (int, error)

// fuzzyFind shows the selector with go-fuzzyfinder on /dev/tty.
func fuzzyFind(m *model) (int, error) {
	return fuzzyfinder.Find(m.items,
		func(i int) string { return m.items[i] },
		fuzzyfinder.WithPromptString("context> "),
		fuzzyfinder.WithHeader("Select an OpenStack context (Enter: switch, Esc: cancel)"),
		fuzzyfinder.WithPreselected(func(i int) bool { return i == m.preselect }),
		fuzzyfinder.WithPreviewWindow(func(i, _, _ int) string { return m.preview(i) }),
	)
}

// Picker selects a context interactively.
type Picker struct {
	// Home is abbreviated to "~" in previews.
	Home string
	find finder
}

// New returns a picker using the terminal UI.
func New(home string) *Picker {
	return &Picker{Home: home, find: fuzzyFind}
}

// Pick shows the contexts of cfg, with current marked, and returns the
// chosen one. It returns session.ErrCancelled if the user cancels.
func (p *Picker) Pick(cfg *config.Config, current string) (config.Context, error) {
	if len(cfg.Contexts) == 0 {
		return config.Context{}, errors.New("no contexts to choose from")
	}
	m := newModel(cfg, current, p.Home)
	i, err := p.find(m)
	switch {
	case errors.Is(err, fuzzyfinder.ErrAbort):
		return config.Context{}, session.ErrCancelled
	case err != nil:
		return config.Context{}, fmt.Errorf(
			"cannot show the context selector: %w; pass a context name instead: ostie ctx <name> (available: %s)",
			err, strings.Join(cfg.Names(), ", "))
	case i < 0 || i >= len(m.contexts):
		return config.Context{}, fmt.Errorf("context selector returned invalid index %d", i)
	}
	return m.contexts[i], nil
}
