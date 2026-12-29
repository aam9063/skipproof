//go:build unix && !linux

package strace

import "os"

// isTerminal is only needed where tracing works, which is Linux.
func isTerminal(*os.File) bool { return false }
