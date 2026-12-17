// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

// Command ostie switches between OpenStack contexts (RC files), kubie-style.
package main

import (
	"os"

	"github.com/coreit-pl/openstack-ostie/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
