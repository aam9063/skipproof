//go:build !unix

package strace

import (
	"os"
	"os/exec"
)

func isolate(*exec.Cmd, chan<- os.Signal) {}

func forward(*exec.Cmd, os.Signal) {}

func exitCode(state *os.ProcessState) int { return state.ExitCode() }
