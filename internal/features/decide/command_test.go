package decide

import (
	"strings"
	"testing"
)

func TestMarkdownCannotBeBrokenByAFileName(t *testing.T) {
	got := markdown(Report{Mode: "shadow", Head: strings.Repeat("a", 40), Jobs: []Job{
		{Job: "unit", Decision: "run", WouldSkip: true, Reason: "inputs-unchanged"},
		{Job: "e2e", Decision: "run", Reason: "input-changed", Path: "a|b`@someone\n.md"},
	}})
	for _, want := range []string{
		"| unit | run (would skip) | inputs-unchanged |\n",
		"| e2e | run | input-changed `a?b?@someone?.md` |\n",
		"shadow mode",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
}
