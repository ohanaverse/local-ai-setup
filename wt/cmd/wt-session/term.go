package main

import "github.com/ohanaverse/local-ai-setup/wt/internal/cli"

// stdoutWidth is the terminal's width in columns, or 0 when stdout is not
// a terminal (a pipe or a file has no width to fit). A seam so tests do not
// depend on where `go test` was run.
var stdoutWidth = cli.StdoutWidth
