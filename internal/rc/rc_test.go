// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package rc

import (
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseFileHorizonV3(t *testing.T) {
	path := filepath.Join("testdata", "horizon-v3-openrc.sh")
	res, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	want := Env{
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
	if !reflect.DeepEqual(res.Env, want) {
		t.Errorf("Env mismatch\n got: %v\nwant: %v", res.Env, want)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("unexpected warnings: %v", res.Warnings)
	}
}

func TestParseFileMissing(t *testing.T) {
	_, err := ParseFile(filepath.Join(t.TempDir(), "nope.rc"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected fs.ErrNotExist, got %v", err)
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		want         Env
		warningLines []int
	}{
		{
			name:  "unquoted value",
			input: "export OS_AUTH_URL=https://keystone.example.com:5000/v3\n",
			want:  Env{"OS_AUTH_URL": "https://keystone.example.com:5000/v3"},
		},
		{
			name:  "double-quoted value with spaces",
			input: `export OS_PROJECT_NAME="my project"` + "\n",
			want:  Env{"OS_PROJECT_NAME": "my project"},
		},
		{
			name:  "double-quoted escapes",
			input: `export OS_PROJECT_NAME="a\"b\\c\nd"` + "\n",
			want:  Env{"OS_PROJECT_NAME": `a"b\c\nd`},
		},
		{
			name:  "single-quoted value is literal",
			input: `export OS_PROJECT_NAME='it\s "quoted"'` + "\n",
			want:  Env{"OS_PROJECT_NAME": `it\s "quoted"`},
		},
		{
			name: "empty region is not exported",
			input: "export OS_REGION_NAME=\"\"\n" +
				"if [ -z \"$OS_REGION_NAME\" ]; then unset OS_REGION_NAME; fi\n",
			want: Env{},
		},
		{
			name:  "empty unquoted value is not exported",
			input: "export OS_REGION_NAME=\n",
			want:  Env{},
		},
		{
			name:  "last definition wins",
			input: "export OS_REGION_NAME=waw\nexport OS_REGION_NAME=krk\n",
			want:  Env{"OS_REGION_NAME": "krk"},
		},
		{
			name:  "later empty definition removes the variable",
			input: "export OS_REGION_NAME=waw\nexport OS_REGION_NAME=''\n",
			want:  Env{},
		},
		{
			name: "hard-coded password is skipped silently",
			input: "export OS_PASSWORD=secret\n" +
				"export OS_PASSWORD='secret'\n" +
				"export OS_USERNAME=jan\n",
			want: Env{"OS_USERNAME": "jan"},
		},
		{
			name: "echo, read and unset are skipped",
			input: "echo \"Please enter $(whoami)\"\n" +
				"read -sr SOMETHING\n" +
				"unset OS_TENANT_ID OS_TENANT_NAME\n" +
				"export OS_USERNAME=jan\n",
			want: Env{"OS_USERNAME": "jan"},
		},
		{
			name:  "CRLF line endings",
			input: "export OS_USERNAME=\"jan\"\r\nexport OS_INTERFACE=public\r\n",
			want:  Env{"OS_USERNAME": "jan", "OS_INTERFACE": "public"},
		},
		{
			name:  "UTF-8 BOM",
			input: "\xEF\xBB\xBFexport OS_USERNAME=jan\n",
			want:  Env{"OS_USERNAME": "jan"},
		},
		{
			name:  "no trailing newline",
			input: "export OS_USERNAME=jan",
			want:  Env{"OS_USERNAME": "jan"},
		},
		{
			name: "trailing comments",
			input: "export OS_USERNAME=jan # login\n" +
				"export OS_INTERFACE=\"public\"\t# interface\n" +
				"export OS_REGION_NAME='krk' #\n",
			want: Env{"OS_USERNAME": "jan", "OS_INTERFACE": "public", "OS_REGION_NAME": "krk"},
		},
		{
			name:  "indented lines",
			input: "   export OS_USERNAME=jan   \n\t# comment\n",
			want:  Env{"OS_USERNAME": "jan"},
		},
		{
			name: "unknown line produces a warning and parsing continues",
			input: "export OS_USERNAME=jan\n" +
				"some_command --flag\n" +
				"export OS_INTERFACE=public\n",
			want:         Env{"OS_USERNAME": "jan", "OS_INTERFACE": "public"},
			warningLines: []int{2},
		},
		{
			name:         "non OS_ export produces a warning",
			input:        "export PATH=/usr/bin\nexport OS_USERNAME=jan\n",
			want:         Env{"OS_USERNAME": "jan"},
			warningLines: []int{1},
		},
		{
			name:         "non OS_ export with expansion is only a warning",
			input:        "export FOO=$HOME\n",
			want:         Env{},
			warningLines: []int{1},
		},
		{
			name:         "assignment without export produces a warning",
			input:        "OS_USERNAME=jan\n",
			want:         Env{},
			warningLines: []int{1},
		},
		{
			name:         "unset of non OS_ variable produces a warning",
			input:        "unset FOO\n",
			want:         Env{},
			warningLines: []int{1},
		},
		{
			name:         "empty-check with mismatched names produces a warning",
			input:        "if [ -z \"$OS_REGION_NAME\" ]; then unset OS_USERNAME; fi\n",
			want:         Env{},
			warningLines: []int{1},
		},
		{
			name:  "empty-check with braces",
			input: "if [ -z \"${OS_REGION_NAME}\" ]; then unset OS_REGION_NAME; fi\n",
			want:  Env{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Parse(strings.NewReader(tt.input), "test.rc")
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(res.Env, tt.want) {
				t.Errorf("Env mismatch\n got: %v\nwant: %v", res.Env, tt.want)
			}
			var gotLines []int
			for _, w := range res.Warnings {
				gotLines = append(gotLines, w.Line)
				if w.File != "test.rc" {
					t.Errorf("warning file = %q, want test.rc", w.File)
				}
			}
			if !reflect.DeepEqual(gotLines, tt.warningLines) {
				t.Errorf("warning lines = %v, want %v (warnings: %v)", gotLines, tt.warningLines, res.Warnings)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		line    int
		msgPart string
	}{
		{"dollar in unquoted value", "export OS_USERNAME=jan\nexport OS_AUTH_URL=$URL\n", 2, "not supported"},
		{"dollar in double quotes", "export OS_AUTH_URL=\"${URL}\"\n", 1, "not supported"},
		{"dollar in single quotes", "export OS_AUTH_URL='$URL'\n", 1, "not supported"},
		{"command substitution", "export OS_AUTH_URL=$(cat /etc/url)\n", 1, "not supported"},
		{"backtick", "export OS_AUTH_URL=`cat /etc/url`\n", 1, "not supported"},
		{"backtick in double quotes", "export OS_AUTH_URL=\"`id`\"\n", 1, "not supported"},
		{"unterminated double quote", "export OS_PROJECT_NAME=\"abc\n", 1, "unterminated"},
		{"unterminated single quote", "export OS_PROJECT_NAME='abc\n", 1, "unterminated"},
		{"concatenated quoted strings", "export OS_PROJECT_NAME=\"a\"b\n", 1, "after value"},
		{"command after value", "export OS_PROJECT_NAME=a; rm -rf /\n", 1, "unsupported"},
		{"second word after value", "export OS_PROJECT_NAME=a b\n", 1, "after value"},
		{"comment without space after quote", "export OS_PROJECT_NAME=\"a\"#x\n", 1, "after value"},
		{"pipe in unquoted value", "export OS_PROJECT_NAME=a|b\n", 1, "unsupported"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.input), "test.rc")
			var perr *Error
			if !errors.As(err, &perr) {
				t.Fatalf("expected *Error, got %v", err)
			}
			if perr.Line != tt.line {
				t.Errorf("line = %d, want %d", perr.Line, tt.line)
			}
			if perr.File != "test.rc" {
				t.Errorf("file = %q, want test.rc", perr.File)
			}
			if !strings.Contains(perr.Msg, tt.msgPart) {
				t.Errorf("message %q does not contain %q", perr.Msg, tt.msgPart)
			}
			if !strings.HasPrefix(err.Error(), "test.rc:") {
				t.Errorf("Error() = %q, want prefix test.rc:", err.Error())
			}
		})
	}
}

func TestWarningString(t *testing.T) {
	w := Warning{File: "a.rc", Line: 7, Msg: "unrecognized line, ignored"}
	if got, want := w.String(), "a.rc:7: unrecognized line, ignored"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestEnvKeysSorted(t *testing.T) {
	e := Env{"OS_B": "2", "OS_A": "1", "OS_C": "3"}
	if got, want := e.Keys(), []string{"OS_A", "OS_B", "OS_C"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Keys() = %v, want %v", got, want)
	}
}
