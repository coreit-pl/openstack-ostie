// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package info renders the details of a context, as shown by "ostie info"
// and in the TUI preview.
package info

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/coreit-pl/openstack-ostie/internal/rc"
)

// Data describes a context.
type Data struct {
	// Context is the context name.
	Context string
	// File is the RC file path; empty if unknown.
	File string
	// Env holds the OS_* variables (OS_PASSWORD is never included).
	Env rc.Env
	// PasswordSet tells whether a password is available.
	PasswordSet bool
	// Stale tells whether the RC file changed since it was loaded.
	Stale bool
	// OmitPassword leaves out the password line (used by the TUI preview,
	// where the password state is not meaningful).
	OmitPassword bool
}

// variables shown in dedicated fields; others are listed at the end.
var shown = map[string]bool{
	"OS_AUTH_URL":            true,
	"OS_PROJECT_NAME":        true,
	"OS_PROJECT_ID":          true,
	"OS_USER_DOMAIN_NAME":    true,
	"OS_USER_DOMAIN_ID":      true,
	"OS_PROJECT_DOMAIN_NAME": true,
	"OS_PROJECT_DOMAIN_ID":   true,
	"OS_USERNAME":            true,
	"OS_REGION_NAME":         true,
	"OS_INTERFACE":           true,
	"OS_PASSWORD":            true,
}

// Text writes d in the human-readable format. home, if not empty, is
// abbreviated to "~" in the file path.
func Text(w io.Writer, d Data, home string) error {
	var b strings.Builder
	field := func(label, value string) {
		if value != "" {
			fmt.Fprintf(&b, "%-11s%s\n", label+":", value)
		}
	}
	env := d.Env

	field("Context", d.Context)
	field("File", abbreviateHome(d.File, home))
	field("Auth URL", env["OS_AUTH_URL"])
	field("Project", project(env))
	field("Domain", domain(env))
	field("User", env["OS_USERNAME"])
	field("Region", env["OS_REGION_NAME"])
	field("Interface", env["OS_INTERFACE"])
	switch {
	case d.OmitPassword:
	case d.PasswordSet:
		field("Password", "set")
	default:
		field("Password", "not set")
	}
	for _, k := range env.Keys() {
		if !shown[k] && env[k] != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, env[k])
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func project(env rc.Env) string {
	name, id := env["OS_PROJECT_NAME"], env["OS_PROJECT_ID"]
	switch {
	case name != "" && id != "":
		return fmt.Sprintf("%s (%s)", name, id)
	case name != "":
		return name
	}
	return id
}

func domain(env rc.Env) string {
	var parts []string
	if v := first(env["OS_USER_DOMAIN_NAME"], env["OS_USER_DOMAIN_ID"]); v != "" {
		parts = append(parts, "user="+v)
	}
	if v := first(env["OS_PROJECT_DOMAIN_NAME"], env["OS_PROJECT_DOMAIN_ID"]); v != "" {
		parts = append(parts, "project="+v)
	}
	return strings.Join(parts, ", ")
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func abbreviateHome(path, home string) string {
	if path == "" || home == "" {
		return path
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	if rel == "." {
		return "~"
	}
	return "~" + string(filepath.Separator) + rel
}

// JSON writes d as a JSON object: the OS_* variables plus "context", "file",
// "password_set" and "stale".
func JSON(w io.Writer, d Data) error {
	obj := map[string]any{
		"context":      d.Context,
		"file":         d.File,
		"password_set": d.PasswordSet,
		"stale":        d.Stale,
	}
	for k, v := range d.Env {
		if k != "OS_PASSWORD" {
			obj[k] = v
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(obj)
}
