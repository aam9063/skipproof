package calc

import (
	"os"
	"strings"
	"testing"
)

func TestAdd(t *testing.T) {
	want, err := os.ReadFile("testdata/want.txt")
	if err != nil {
		t.Fatal(err)
	}
	if Add(1, 2) != 3 || strings.TrimSpace(string(want)) != "3" {
		t.Fatal("wrong sum")
	}
}
