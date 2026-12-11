// Command hat switches the current shell between orgs.
package main

import (
	"os"

	"github.com/mdeterman/hat/internal/cli"
)

// version is set by the release build (-ldflags "-X main.version=...").
var version = "dev"

func main() { os.Exit(cli.Execute(version)) }
