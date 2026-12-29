package platform

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// Origin describes what started this run. A value that cannot be read is left
// empty, which never authorises a record.
func (System) Origin(ctx context.Context) core.Origin {
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		return core.Origin{CI: true, Event: os.Getenv("GITHUB_EVENT_NAME"), Ref: os.Getenv("GITHUB_REF")}
	}
	out, err := exec.CommandContext(ctx, "git", "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err != nil {
		return core.Origin{}
	}
	return core.Origin{Branch: strings.TrimSpace(string(out))}
}

// Platform identifies this machine. The image of a CI runner that does not
// name it is unknown.
func (System) Platform() core.Platform {
	p := core.Platform{OS: runtime.GOOS, Arch: runtime.GOARCH, Image: "local"}
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		p.Image = strings.TrimSpace(os.Getenv("ImageOS") + " " + os.Getenv("ImageVersion"))
	}
	return p
}
