// Package vyossflow carries the release version, the one fact every
// other place in the repository either reads or is checked against.
//
// The VERSION file at the repository root is the single source of
// truth: this package embeds it for the binary, CI and Docker read it
// directly, and scripts/version.sh keeps the static copies that cannot
// read it (the localized READMEs, the website posts, the demo
// recording) in step and fails the check when one is missed.
package vyossflow

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var versionFile string

// Version is the release version from the VERSION file, without a
// leading "v".
var Version = strings.TrimSpace(versionFile)
