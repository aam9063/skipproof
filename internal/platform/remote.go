package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var githubRemote = regexp.MustCompile(`github\.com[:/]([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// OriginRepository returns owner/name of the origin remote, or of the workflow
// that is running.
func (System) OriginRepository(ctx context.Context) (string, error) {
	if repository := os.Getenv("GITHUB_REPOSITORY"); repository != "" {
		return repository, nil
	}
	out, err := exec.CommandContext(ctx, "git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", gitError("remote get-url", err)
	}
	match := githubRemote.FindStringSubmatch(strings.TrimSpace(string(out)))
	if match == nil {
		return "", errors.New("the origin remote is not on github.com")
	}
	return match[1], nil
}

// GitHubToken returns the token of the environment or of the gh CLI. It is
// empty when there is none, which only public repositories accept.
func (System) GitHubToken(ctx context.Context) string {
	for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(name)); token != "" {
			return token
		}
	}
	out, err := exec.CommandContext(ctx, "gh", "auth", "token").Output()
	if err != nil {
		return "" // gh is absent or signed out
	}
	return strings.TrimSpace(string(out))
}
