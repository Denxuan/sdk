//go:build windows

package service

import (
	"io"
	"os"

	"golang.org/x/sys/windows"
)

func enableVirtualTerminal(out io.Writer) {
	file, ok := out.(*os.File)
	if !ok {
		return
	}
	handle := windows.Handle(file.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return
	}
	_ = windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
}
