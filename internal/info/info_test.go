// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package info

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/coreit-pl/openstack-ostie/internal/rc"
)

func horizonEnv() rc.Env {
	return rc.Env{
		"OS_AUTH_URL":             "https://apiserver",
		"OS_PROJECT_ID":           "1234567890",
		"OS_PROJECT_NAME":         "masked",
		"OS_USER_DOMAIN_NAME":     "Default",
		"OS_PROJECT_DOMAIN_ID":    "default",
		"OS_USERNAME":             "jan.kowalski",
		"OS_REGION_NAME":          "krk",
		"OS_INTERFACE":            "public",
		"OS_IDENTITY_API_VERSION": "3",
	}
}

func TestText(t *testing.T) {
	var buf bytes.Buffer
	d := Data{
		Context:     "prod-waw",
		File:        "/home/jan/.config/openstack/prod-waw.rc",
		Env:         horizonEnv(),
		PasswordSet: true,
	}
	if err := Text(&buf, d, "/home/jan"); err != nil {
		t.Fatal(err)
	}
	want := `Context:   prod-waw
File:      ~/.config/openstack/prod-waw.rc
Auth URL:  https://apiserver
Project:   masked (1234567890)
Domain:    user=Default, project=default
User:      jan.kowalski
Region:    krk
Interface: public
Password:  set
OS_IDENTITY_API_VERSION: 3
`
	if buf.String() != want {
		t.Errorf("Text:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestTextMinimal(t *testing.T) {
	var buf bytes.Buffer
	d := Data{Context: "x", Env: rc.Env{"OS_PROJECT_ID": "42", "OS_USER_DOMAIN_ID": "d1", "OS_PASSWORD": "secret"}}
	if err := Text(&buf, d, ""); err != nil {
		t.Fatal(err)
	}
	want := "Context:   x\nProject:   42\nDomain:    user=d1\nPassword:  not set\n"
	if buf.String() != want {
		t.Errorf("Text:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestTextOmitPassword(t *testing.T) {
	var buf bytes.Buffer
	if err := Text(&buf, Data{Context: "x", OmitPassword: true}, ""); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "Context:   x\n" {
		t.Errorf("Text = %q", buf.String())
	}
}

func TestAbbreviateHome(t *testing.T) {
	tests := []struct{ path, home, want string }{
		{"/home/jan/a.rc", "/home/jan", "~/a.rc"},
		{"/home/jan", "/home/jan", "~"},
		{"/home/janek/a.rc", "/home/jan", "/home/janek/a.rc"},
		{"/etc/a.rc", "/home/jan", "/etc/a.rc"},
		{"/home/jan/a.rc", "", "/home/jan/a.rc"},
		{"", "/home/jan", ""},
	}
	for _, tt := range tests {
		if got := abbreviateHome(tt.path, tt.home); got != tt.want {
			t.Errorf("abbreviateHome(%q, %q) = %q, want %q", tt.path, tt.home, got, tt.want)
		}
	}
}

func TestJSON(t *testing.T) {
	var buf bytes.Buffer
	env := horizonEnv()
	env["OS_PASSWORD"] = "secret"
	d := Data{Context: "prod", File: "/f.rc", Env: env, PasswordSet: true, Stale: true}
	if err := JSON(&buf, d); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["OS_PASSWORD"]; ok {
		t.Error("password leaked into JSON")
	}
	for k, v := range map[string]any{"context": "prod", "file": "/f.rc", "password_set": true, "stale": true, "OS_REGION_NAME": "krk"} {
		if !reflect.DeepEqual(got[k], v) {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}
