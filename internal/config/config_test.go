// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeRC creates an RC file with the given username in dir.
func writeRC(t *testing.T, dir, fileName, user string) string {
	t.Helper()
	p := filepath.Join(dir, fileName)
	content := "export OS_AUTH_URL=https://keystone.example.com/v3\n"
	if user != "" {
		content += "export OS_USERNAME=\"" + user + "\"\n"
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func discover(t *testing.T, dir string) *Config {
	t.Helper()
	cfg, err := Discover(dir)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	return cfg
}

func TestDir(t *testing.T) {
	home := func() (string, error) { return "/home/u", nil }
	noHome := func() (string, error) { return "", errors.New("no home") }

	tests := []struct {
		name    string
		env     map[string]string
		home    func() (string, error)
		want    string
		wantErr bool
	}{
		{"default", nil, home, "/home/u/.config/openstack", false},
		{"XDG_CONFIG_HOME", map[string]string{"XDG_CONFIG_HOME": "/xdg"}, home, "/xdg/openstack", false},
		{"relative XDG_CONFIG_HOME ignored", map[string]string{"XDG_CONFIG_HOME": "rel"}, home, "/home/u/.config/openstack", false},
		{"OSTIE_DIR wins", map[string]string{"OSTIE_DIR": "/custom", "XDG_CONFIG_HOME": "/xdg"}, home, "/custom", false},
		{"no home", nil, noHome, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := dir(func(k string) string { return tt.env[k] }, tt.home)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("dir = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDirRelativeOSTIEDirMadeAbsolute(t *testing.T) {
	got, err := dir(func(k string) string {
		if k == "OSTIE_DIR" {
			return "rel/dir"
		}
		return ""
	}, func() (string, error) { return "/home/u", nil })
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) || !strings.HasSuffix(got, filepath.Join("rel", "dir")) {
		t.Errorf("dir = %q, want absolute path ending in rel/dir", got)
	}
}

func TestDiscoverMissingDir(t *testing.T) {
	cfg := discover(t, filepath.Join(t.TempDir(), "missing"))
	if len(cfg.Contexts) != 0 || cfg.Default != "" || len(cfg.Warnings) != 0 {
		t.Errorf("expected empty config, got %+v", cfg)
	}
}

func TestDiscoverFilePatterns(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "prod-waw.rc", "jan")
	writeRC(t, d, "masked-openrc.sh", "jan")
	writeRC(t, d, "clouds.yaml", "")
	writeRC(t, d, "secure.yaml", "")
	writeRC(t, d, "notes.txt", "")
	writeRC(t, d, "other.sh", "")
	writeRC(t, d, ".hidden.rc", "jan")
	if err := os.Mkdir(filepath.Join(d, "dir.rc"), 0o700); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(d, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	writeRC(t, sub, "nested.rc", "jan")

	cfg := discover(t, d)
	if got, want := cfg.Names(), []string{"masked", "prod-waw"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if cfg.Default != "" {
		t.Errorf("Default = %q, want empty", cfg.Default)
	}
	if len(cfg.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", cfg.Warnings)
	}
	if ctx, _ := cfg.Lookup("masked"); ctx.Path != filepath.Join(d, "masked-openrc.sh") {
		t.Errorf("masked path = %q", ctx.Path)
	}
}

func TestDiscoverSortedAndSymlinkedContexts(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "zeta.rc", "jan")
	writeRC(t, d, "alpha.rc", "jan")
	symlink(t, "zeta.rc", filepath.Join(d, "beta.rc"))

	cfg := discover(t, d)
	if got, want := cfg.Names(), []string{"alpha", "beta", "zeta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestDiscoverNameConflict(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "a.rc", "jan")
	writeRC(t, d, "a-openrc.sh", "jan")

	_, err := Discover(d)
	if err == nil || !strings.Contains(err.Error(), `context "a"`) ||
		!strings.Contains(err.Error(), "a.rc") || !strings.Contains(err.Error(), "a-openrc.sh") {
		t.Fatalf("expected conflict error naming both files, got %v", err)
	}
}

func TestDiscoverInvalidName(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "good.rc", "jan")
	writeRC(t, d, "bad name.rc", "jan")
	writeRC(t, d, "-dash.rc", "jan")
	writeRC(t, d, "$(x).rc", "jan")

	cfg := discover(t, d)
	if got, want := cfg.Names(), []string{"good"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if len(cfg.Warnings) != 3 {
		t.Errorf("expected 3 warnings, got %v", cfg.Warnings)
	}
}

func TestDiscoverBrokenSymlinkContext(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "good.rc", "jan")
	symlink(t, "missing.rc", filepath.Join(d, "broken.rc"))

	cfg := discover(t, d)
	if got, want := cfg.Names(), []string{"good"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if len(cfg.Warnings) != 1 || !strings.Contains(cfg.Warnings[0], "broken.rc") {
		t.Errorf("expected warning about broken.rc, got %v", cfg.Warnings)
	}
}

func TestDefaultSymlinkToContext(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "prod-waw.rc", "jan")
	writeRC(t, d, "dev-krk.rc", "jan")
	symlink(t, "prod-waw.rc", filepath.Join(d, DefaultFile))

	cfg := discover(t, d)
	if cfg.Default != "prod-waw" {
		t.Errorf("Default = %q, want prod-waw", cfg.Default)
	}
	if got, want := cfg.Names(), []string{"dev-krk", "prod-waw"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v (default must not be listed)", got, want)
	}
	ctx, ok := cfg.Lookup("default")
	if !ok || ctx.Name != "prod-waw" {
		t.Errorf("Lookup(default) = %+v, %v; want prod-waw alias", ctx, ok)
	}
}

func TestDefaultAbsoluteSymlinkToContext(t *testing.T) {
	d := t.TempDir()
	p := writeRC(t, d, "prod.rc", "jan")
	symlink(t, p, filepath.Join(d, DefaultFile))

	if cfg := discover(t, d); cfg.Default != "prod" {
		t.Errorf("Default = %q, want prod", cfg.Default)
	}
}

func TestDefaultSymlinkPrefersDirectTarget(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "real.rc", "jan")
	symlink(t, "real.rc", filepath.Join(d, "alias.rc"))
	symlink(t, "real.rc", filepath.Join(d, "zalias.rc"))
	symlink(t, "zalias.rc", filepath.Join(d, DefaultFile))

	if cfg := discover(t, d); cfg.Default != "zalias" {
		t.Errorf("Default = %q, want zalias (the direct target)", cfg.Default)
	}
}

func TestDefaultSymlinkViaResolvedPath(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "prod.rc", "jan")
	// default.rc -> ./sub/../prod.rc is not textually equal to the context
	// path, but resolves to the same file.
	if err := os.Mkdir(filepath.Join(d, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, "sub/../prod.rc", filepath.Join(d, DefaultFile))

	if cfg := discover(t, d); cfg.Default != "prod" {
		t.Errorf("Default = %q, want prod", cfg.Default)
	}
}

func TestDefaultSymlinkOutsideDir(t *testing.T) {
	d := t.TempDir()
	outside := writeRC(t, t.TempDir(), "elsewhere.rc", "jan")
	writeRC(t, d, "prod.rc", "jan")
	symlink(t, outside, filepath.Join(d, DefaultFile))

	cfg := discover(t, d)
	if cfg.Default != DefaultName {
		t.Errorf("Default = %q, want %q", cfg.Default, DefaultName)
	}
	if got, want := cfg.Names(), []string{"default", "prod"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
	if ctx, _ := cfg.Lookup("default"); ctx.Path != filepath.Join(d, DefaultFile) {
		t.Errorf("default path = %q", ctx.Path)
	}
}

func TestDefaultRegularFile(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, DefaultFile, "jan")
	writeRC(t, d, "prod.rc", "jan")

	cfg := discover(t, d)
	if cfg.Default != DefaultName {
		t.Errorf("Default = %q, want %q", cfg.Default, DefaultName)
	}
	if got, want := cfg.Names(), []string{"default", "prod"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestDefaultBrokenSymlink(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "prod.rc", "jan")
	symlink(t, "gone.rc", filepath.Join(d, DefaultFile))

	_, err := Discover(d)
	if err == nil || !strings.Contains(err.Error(), "broken symlink") || !strings.Contains(err.Error(), "gone.rc") {
		t.Fatalf("expected broken symlink error, got %v", err)
	}
}

func TestDefaultSymlinkToDirectory(t *testing.T) {
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlink(t, "dir", filepath.Join(d, DefaultFile))

	if _, err := Discover(d); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected error, got %v", err)
	}
}

func TestDefaultIsDirectory(t *testing.T) {
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, DefaultFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(d); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected error, got %v", err)
	}
}

func TestDefaultConflictsWithDefaultOpenrc(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, DefaultFile, "jan")
	writeRC(t, d, "default-openrc.sh", "jan")

	if _, err := Discover(d); err == nil || !strings.Contains(err.Error(), `context "default"`) {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

func TestDefaultSymlinkToDefaultOpenrc(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "default-openrc.sh", "jan")
	symlink(t, "default-openrc.sh", filepath.Join(d, DefaultFile))

	cfg := discover(t, d)
	if cfg.Default != "default" {
		t.Errorf("Default = %q, want default", cfg.Default)
	}
	if got, want := cfg.Names(), []string{"default"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v", got, want)
	}
}

func TestUsernameWarnings(t *testing.T) {
	t.Run("same user", func(t *testing.T) {
		d := t.TempDir()
		writeRC(t, d, "a.rc", "jan")
		writeRC(t, d, "b.rc", "jan")
		writeRC(t, d, "c.rc", "") // no OS_USERNAME
		if cfg := discover(t, d); len(cfg.Warnings) != 0 {
			t.Errorf("unexpected warnings: %v", cfg.Warnings)
		}
	})

	t.Run("different users", func(t *testing.T) {
		d := t.TempDir()
		writeRC(t, d, "a.rc", "jan")
		writeRC(t, d, "b.rc", "anna")
		writeRC(t, d, "c.rc", "jan")
		cfg := discover(t, d)
		if len(cfg.Warnings) != 1 {
			t.Fatalf("expected 1 warning, got %v", cfg.Warnings)
		}
		w := cfg.Warnings[0]
		for _, part := range []string{"anna (b)", "jan (a, c)", "password"} {
			if !strings.Contains(w, part) {
				t.Errorf("warning %q does not contain %q", w, part)
			}
		}
	})

	t.Run("unparsable file is skipped", func(t *testing.T) {
		d := t.TempDir()
		writeRC(t, d, "a.rc", "jan")
		if err := os.WriteFile(filepath.Join(d, "bad.rc"), []byte("export OS_USERNAME=$USER\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := discover(t, d)
		if len(cfg.Warnings) != 0 {
			t.Errorf("unexpected warnings: %v", cfg.Warnings)
		}
		if got, want := cfg.Names(), []string{"a", "bad"}; !reflect.DeepEqual(got, want) {
			t.Errorf("Names() = %v, want %v", got, want)
		}
	})
}

func TestGet(t *testing.T) {
	d := t.TempDir()
	writeRC(t, d, "a.rc", "jan")
	writeRC(t, d, "b.rc", "jan")
	cfg := discover(t, d)

	if ctx, err := cfg.Get("a"); err != nil || ctx.Name != "a" {
		t.Errorf("Get(a) = %+v, %v", ctx, err)
	}

	_, err := cfg.Get("nope")
	var uerr *UnknownContextError
	if !errors.As(err, &uerr) {
		t.Fatalf("expected *UnknownContextError, got %v", err)
	}
	if got, want := err.Error(), `unknown context "nope" (available: a, b)`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	empty := discover(t, t.TempDir())
	if _, err := empty.Get("x"); err == nil || !strings.Contains(err.Error(), "no contexts available") {
		t.Errorf("Get on empty config = %v", err)
	}
	// "default" is not an alias when there is no default context.
	if _, ok := cfg.Lookup("default"); ok {
		t.Error("Lookup(default) succeeded without a default context")
	}
}

func TestMatch(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"prod-waw.rc", "prod-krk.rc", "dev-krk.rc", "test.1.rc"} {
		writeRC(t, d, n, "jan")
	}
	symlink(t, "dev-krk.rc", filepath.Join(d, DefaultFile))
	cfg := discover(t, d)

	tests := []struct {
		name     string
		patterns []string
		want     []string
		errPart  string
	}{
		{"exact name", []string{"dev-krk"}, []string{"dev-krk"}, ""},
		{"glob", []string{"prod-*"}, []string{"prod-krk", "prod-waw"}, ""},
		{"all", []string{"*"}, []string{"dev-krk", "prod-krk", "prod-waw", "test.1"}, ""},
		{"dedup and sort", []string{"prod-waw", "*-krk", "prod-*"}, []string{"dev-krk", "prod-krk", "prod-waw"}, ""},
		{"default alias", []string{"default"}, []string{"dev-krk"}, ""},
		{"dots in names", []string{"test.*"}, []string{"test.1"}, ""},
		{"question mark", []string{"???-krk"}, []string{"dev-krk"}, ""},
		{"no match", []string{"prod-*", "stage-*"}, nil, `no context matches "stage-*"`},
		{"bad pattern", []string{"prod-["}, nil, "invalid pattern"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := cfg.Match(tt.patterns)
			if tt.errPart != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errPart) {
					t.Fatalf("err = %v, want containing %q", err, tt.errPart)
				}
				return
			}
			if err != nil {
				t.Fatalf("Match: %v", err)
			}
			var names []string
			for _, c := range got {
				names = append(names, c.Name)
			}
			if !reflect.DeepEqual(names, tt.want) {
				t.Errorf("Match(%v) = %v, want %v", tt.patterns, names, tt.want)
			}
		})
	}
}
