package buildinfo

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var sourceVersion string

func Version() string { return strings.TrimSpace(sourceVersion) }
