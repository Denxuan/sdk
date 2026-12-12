//go:build !windows

package service

import "io"

func enableVirtualTerminal(io.Writer) {}
