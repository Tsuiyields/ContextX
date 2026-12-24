package services

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// newBackgroundCommand prevents a console from being allocated for helpers
// started by the desktop app. A hidden startup window alone can still flash.
func newBackgroundCommand(ctx context.Context, executable string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NO_WINDOW,
		HideWindow:    true,
	}
	return cmd
}

func newBackgroundPowerShell(ctx context.Context, args ...string) *exec.Cmd {
	return newBackgroundCommand(ctx, "powershell.exe", append([]string{"-NoProfile", "-NonInteractive"}, args...)...)
}
