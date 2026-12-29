//go:build !unix

package strace

import (
	"os"
	"os/exec"
)

var forwarded = []os.Signal{os.Interrupt}

func isolate(*exec.Cmd) {}

func forward(*exec.Cmd, os.Signal) {}

func exitCode(state *os.ProcessState) int { return state.ExitCode() }
