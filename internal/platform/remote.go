package platform

import (
	"context"
	"errors"
	"net/url"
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
	return repositoryOf(strings.TrimSpace(string(out)))
}

func repositoryOf(remote string) (string, error) {
	match := githubRemote.FindStringSubmatch(remote)
	if match == nil {
		return "", errors.New("the origin remote is not on github.com")
	}
	return match[1], nil
}

// GitHubToken returns the token for the API at the given address, or empty,
// which only public repositories accept. Outside a workflow, the token of the
// environment is taken to be a github.com one.
func (System) GitHubToken(ctx context.Context, api string) string {
	host := "github.com"
	if u, err := url.Parse(api); err == nil && u.Host != "" && u.Host != "api.github.com" {
		host = u.Hostname()
	}
	if host == "github.com" || os.Getenv("GITHUB_ACTIONS") == "true" {
		for _, name := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
			if token := strings.TrimSpace(os.Getenv(name)); token != "" {
				return token
			}
		}
	}
	// SAFETY: the host is an argument of its own and comes from a parsed URL.
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname="+host).Output()
	if err != nil {
		return "" // gh is absent or signed out of that host
	}
	return strings.TrimSpace(string(out))
}
