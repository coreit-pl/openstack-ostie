// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package picker

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ktr0731/go-fuzzyfinder"

	"github.com/coreit-pl/openstack-ostie/internal/config"
	"github.com/coreit-pl/openstack-ostie/internal/session"
)

func fixture(t *testing.T) (*config.Config, string) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "openstack")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"dev.rc":  "export OS_AUTH_URL=https://dev/v3\nexport OS_USERNAME=jan\nexport OS_PASSWORD=hardcoded\n",
		"prod.rc": "export OS_AUTH_URL=https://prod/v3\nexport OS_REGION_NAME=waw\nodd line\n",
		"bad.rc":  "export OS_AUTH_URL=$(evil)\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("prod.rc", filepath.Join(dir, config.DefaultFile)); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, home
}

func TestModel(t *testing.T) {
	cfg, home := fixture(t)
	m := newModel(cfg, "dev", home)

	if want := []string{"  bad", "* dev", "  prod (default)"}; !reflect.DeepEqual(m.items, want) {
		t.Errorf("items = %q, want %q", m.items, want)
	}
	if m.preselect != 1 {
		t.Errorf("preselect = %d, want 1", m.preselect)
	}

	if m := newModel(cfg, "", home); m.preselect != -1 || strings.Contains(strings.Join(m.items, ""), "*") {
		t.Errorf("without current: preselect=%d items=%q", m.preselect, m.items)
	}
}

func TestPreview(t *testing.T) {
	cfg, home := fixture(t)
	m := newModel(cfg, "", home)

	dev := m.preview(1)
	for _, part := range []string{"Context:   dev\n", "File:      ~/.config/openstack/dev.rc\n", "Auth URL:  https://dev/v3\n", "User:      jan\n"} {
		if !strings.Contains(dev, part) {
			t.Errorf("dev preview lacks %q:\n%s", part, dev)
		}
	}
	if strings.Contains(dev, "Password") || strings.Contains(dev, "hardcoded") {
		t.Errorf("preview must not show password information:\n%s", dev)
	}

	if prod := m.preview(2); !strings.Contains(prod, "Region:    waw") || !strings.Contains(prod, "warning: line 3: unrecognized line") {
		t.Errorf("prod preview:\n%s", prod)
	}
	if bad := m.preview(0); !strings.Contains(bad, "Cannot load this context") || !strings.Contains(bad, "bad.rc:1:") {
		t.Errorf("bad preview:\n%s", bad)
	}
	if m.preview(-1) != "" || m.preview(3) != "" {
		t.Error("out-of-range preview should be empty")
	}

	// Cached: a changed file is not re-read while the selector is open.
	if err := os.WriteFile(cfg.Contexts[1].Path, []byte("export OS_AUTH_URL=https://changed/v3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if m.preview(1) != dev {
		t.Error("preview not cached")
	}
}

func TestPick(t *testing.T) {
	cfg, home := fixture(t)

	tests := []struct {
		name    string
		find    finder
		want    string
		wantErr func(error) bool
	}{
		{
			name: "selection",
			find: func(m *model) (int, error) { return 2, nil },
			want: "prod",
		},
		{
			name:    "abort maps to cancelled",
			find:    func(m *model) (int, error) { return 0, fuzzyfinder.ErrAbort },
			wantErr: func(err error) bool { return errors.Is(err, session.ErrCancelled) },
		},
		{
			name: "terminal error suggests passing a name",
			find: func(m *model) (int, error) { return 0, errors.New("open /dev/tty: no such device") },
			wantErr: func(err error) bool {
				return err != nil && strings.Contains(err.Error(), "/dev/tty") &&
					strings.Contains(err.Error(), "ostie ctx <name>") && strings.Contains(err.Error(), "bad, dev, prod")
			},
		},
		{
			name:    "invalid index",
			find:    func(m *model) (int, error) { return 7, nil },
			wantErr: func(err error) bool { return err != nil && strings.Contains(err.Error(), "invalid index") },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &Picker{Home: home, find: tt.find}
			got, err := p.Pick(cfg, "dev")
			if tt.wantErr != nil {
				if !tt.wantErr(err) {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != tt.want {
				t.Errorf("picked %q, want %q", got.Name, tt.want)
			}
		})
	}
}

func TestPickNoContexts(t *testing.T) {
	p := &Picker{find: func(*model) (int, error) { t.Fatal("find called"); return 0, nil }}
	if _, err := p.Pick(&config.Config{}, ""); err == nil {
		t.Fatal("expected error")
	}
}

func TestNew(t *testing.T) {
	if p := New("/home/u"); p.find == nil || p.Home != "/home/u" {
		t.Errorf("New = %+v", p)
	}
}
