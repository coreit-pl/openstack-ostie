// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Package version reports the version of the ostie binary.
package version

import (
	"fmt"
	"runtime/debug"
)

// Set at build time with -ldflags "-X .../internal/version.Version=...".
var (
	Version = ""
	Commit  = ""
	Date    = ""
)

// Info is the resolved version information.
type Info struct {
	Version, Commit, Date string
}

// Get returns the version information: values injected with -ldflags first,
// then Go build information (module version from "go install ...@vX.Y.Z",
// VCS revision and time from a build in a git checkout), then "dev".
func Get() Info {
	bi, _ := debug.ReadBuildInfo()
	return resolve(Version, Commit, Date, bi)
}

func resolve(version, commit, date string, bi *debug.BuildInfo) Info {
	info := Info{Version: version, Commit: commit, Date: date}
	if bi != nil {
		if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
					if len(info.Commit) > 7 {
						info.Commit = info.Commit[:7]
					}
				}
			case "vcs.time":
				if info.Date == "" {
					info.Date = s.Value
				}
			}
		}
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	return info
}

// String formats the version as "<version> (<commit>, <date>)", leaving out
// unknown parts.
func (i Info) String() string {
	switch {
	case i.Commit != "" && i.Date != "":
		return fmt.Sprintf("%s (%s, %s)", i.Version, i.Commit, i.Date)
	case i.Commit != "":
		return fmt.Sprintf("%s (%s)", i.Version, i.Commit)
	case i.Date != "":
		return fmt.Sprintf("%s (%s)", i.Version, i.Date)
	}
	return i.Version
}

// Notice is the copyright and license notice printed by "ostie version".
const Notice = `Copyright (C) 2026 coreIT.pl
License GPL-3.0-or-later <https://www.gnu.org/licenses/gpl-3.0.html>
This is free software; there is NO WARRANTY, to the extent permitted by law.
`
