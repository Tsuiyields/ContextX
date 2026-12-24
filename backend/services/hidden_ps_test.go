package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestBackgroundCommandHasNoConsole(t *testing.T) {
	const helper = "CONTEXTX_BACKGROUND_COMMAND_TEST"
	if os.Getenv(helper) == "1" {
		console, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if console != 0 {
			fmt.Print("has console")
			os.Exit(2)
		}
		fmt.Print("no console")
		os.Exit(7)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := newBackgroundCommand(ctx, os.Args[0], "-test.run=^TestBackgroundCommandHasNoConsole$")
	cmd.Env = append(os.Environ(), helper+"=1")
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || string(output) != "no console" {
		t.Fatalf("background process: output %q, error %v", output, err)
	}
}

func TestBackgroundPowerShellPreservesOutput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	output, err := newBackgroundPowerShell(ctx, "-Command", "[Console]::Write('ContextX')").CombinedOutput()
	if err != nil || string(output) != "ContextX" {
		t.Fatalf("background PowerShell: output %q, error %v", output, err)
	}
}
