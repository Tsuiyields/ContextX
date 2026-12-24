package services

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unsafe"
)

// LauncherService validates and test-launches configured programs (doc §9).
// Real launches run as the normal user — never elevated (doc §14).
type LauncherService struct{}

var getBinaryType = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetBinaryTypeW")

func NewLauncherService() *LauncherService {
	return &LauncherService{}
}

// ValidateExecutable checks the path exists and looks like a Windows
// executable. Returns a user-actionable error otherwise.
func (s *LauncherService) ValidateExecutable(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("%w: executable path is empty", ErrInvalidInput)
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return fmt.Errorf("%w: %q must be an absolute .exe path", ErrInvalidInput, path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%w: %q is not accessible: %v", ErrInvalidInput, path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: %q is a directory", ErrInvalidInput, path)
	}

	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var executableType uint32
	ok, _, binaryErr := getBinaryType.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&executableType)))
	if ok == 0 || (executableType != 0 && executableType != 6) {
		// Packaged app execution aliases (e.g. wt.exe) are not PE files.
		var alias windows.Win32finddata
		const appExecutionAlias = 0x8000001b
		handle, err := windows.FindFirstFile(name, &alias)
		if err == nil {
			windows.FindClose(handle)
			if alias.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && alias.Reserved0 == appExecutionAlias {
				return nil
			}
		}
		if ok != 0 {
			return fmt.Errorf("%w: %q is not a supported Windows executable", ErrInvalidInput, path)
		}
		return fmt.Errorf("%w: %q is not a Windows executable: %v", ErrInvalidInput, path, binaryErr)
	}

	return nil
}

// LaunchInput describes one test launch.
type LaunchInput struct {
	Executable string
	Arguments  []string
	Template   *string
	WorkingDir string
}

// TestLaunch starts the program detached and reports spawn failures. It does
// not wait for exit — the menu must never block on the target program.
func (s *LauncherService) TestLaunch(in LaunchInput) error {
	if err := s.ValidateExecutable(in.Executable); err != nil {
		return err
	}
	args := in.Arguments
	if in.Template != nil {
		var err error
		args, err = sampleTemplateArgs(*in.Template)
		if err != nil {
			return err
		}
	}
	cmd := exec.Command(strings.TrimSpace(in.Executable), args...)
	cmd.Dir = in.WorkingDir
	if cmd.Dir == "" && in.Template != nil {
		cmd.Dir = sampleLaunchDirectory()
	}
	// Detach: the child outlives this process and no console window is
	// created for windowed executables.
	cmd.SysProcAttr = detachedProcAttr()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch %q: %w", in.Executable, err)
	}
	// Release the OS process handle; we deliberately do not wait.
	go func() { _ = cmd.Wait() }()
	return nil
}

var errNotSupported = errors.New("not supported on this platform")

// guard so the file stays Windows-only explicit.
var _ = errNotSupported

var launchToken = regexp.MustCompile(`\{(?:file|files|selection|folder|filename|directory)\}`)

func sampleTemplateArgs(template string) ([]string, error) {
	args, err := windows.DecomposeCommandLine("contextx " + template)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	sampleDir := sampleLaunchDirectory()
	sampleFile := filepath.Join(sampleDir, "win.ini")
	expanded := false
	for i, arg := range args[1:] {
		args[i+1] = launchToken.ReplaceAllStringFunc(arg, func(token string) string {
			expanded = true
			switch token {
			case "{folder}", "{directory}":
				return sampleDir
			case "{filename}":
				return filepath.Base(sampleFile)
			default:
				return sampleFile
			}
		})
	}
	if !expanded {
		args = append(args, sampleFile)
	}
	return args[1:], nil
}

func sampleLaunchDirectory() string {
	if dir := os.Getenv("WINDIR"); dir != "" {
		return dir
	}
	return `C:\Windows`
}
