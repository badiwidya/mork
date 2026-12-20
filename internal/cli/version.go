package cli

import (
	"fmt"
	"io"
	"runtime/debug"
)

// Version is overridden at build time via -ldflags "-X github.com/badiwidya/mork/internal/cli.Version=...".
var Version = "dev"

func writeVersion(w io.Writer) {
	_, _ = fmt.Fprintf(w, "mork %s\n", buildVersion())
}

func buildVersion() string {
	if Version != "" && Version != "dev" {
		return Version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if modified == "true" {
		rev += "-dirty"
	}
	return fmt.Sprintf("dev (%s)", rev)
}
