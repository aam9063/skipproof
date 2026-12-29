package platform

import "testing"

func TestRepositoryOf(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/o/r":            "o/r",
		"https://github.com/o/r.git":        "o/r",
		"git@github.com:o/r.git":            "o/r",
		"ssh://git@github.com/o/r.name/":    "o/r.name",
		"https://gitlab.com/o/r":            "",
		"/home/someone/github.com-mirror/r": "",
	} {
		if got, err := repositoryOf(remote); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q %v", remote, got, err)
		}
	}
}

func TestTheEnvironmentTokenStaysWithGitHub(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "secret")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("PATH", "") // no gh
	system := System{}
	if system.GitHubToken(t.Context(), "") != "secret" || system.GitHubToken(t.Context(), "https://api.github.com") != "secret" {
		t.Error("no token for github.com")
	}
	if system.GitHubToken(t.Context(), "https://elsewhere.example/api/v3") != "" {
		t.Error("the token would leave for another host")
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	if system.GitHubToken(t.Context(), "https://ghe.example/api/v3") != "secret" {
		t.Error("no token for the workflow's own server")
	}
}
