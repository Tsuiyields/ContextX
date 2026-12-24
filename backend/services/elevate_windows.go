package services

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runElevatedHiddenPS 以管理员身份静默执行一段 PowerShell 脚本。
//
// UAC 对话框显示的是"被提权的程序":为了让 UAC 显示 ContextX(而非
// "Windows PowerShell"),我们提权的是**自己的 exe**(contextx.exe),由它
// 的 --elevated-ps 子命令在提权后执行脚本。exe 图标/名称/发布者即为
// UAC 上显示的内容。
//
// 流程: contextx.exe(普通) --runas--> contextx.exe --elevated-ps <scriptFile>
//       --> powershell -File <scriptFile> (no console)
// 完成信号 = resultFile 出现(AppInfo 托管提权进程,hProcess 常不回传)。
func runElevatedHiddenPS(script, resultFile string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate self: %w", err)
	}

	// 脚本落到文件,避免命令行长度/编码问题(UTF-8 BOM 让 PS 5.1 正确读中文)
	scriptPath := resultFile + ".ps1"
	if err := os.WriteFile(scriptPath, append([]byte("\xef\xbb\xbf"), []byte(script)...), 0o644); err != nil {
		return fmt.Errorf("write elevated script: %w", err)
	}
	defer os.Remove(scriptPath)

	params := fmt.Sprintf(`--elevated-ps "%s"`, scriptPath)

	r1, callErr := shellExecuteRunAs(self, params)
	if r1 == 0 {
		_ = callErr
		return fmt.Errorf("提权被拒绝或失败")
	}

	if resultFile != "" {
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(resultFile); err == nil {
				return nil
			}
			time.Sleep(150 * time.Millisecond)
		}
		return fmt.Errorf("提权操作超时未完成")
	}
	return nil
}

// RunElevatedPowerShellScript is the --elevated-ps entry point: runs the
// script file in a hidden PowerShell and writes its exit code to <file>.exit.
func RunElevatedPowerShellScript(scriptPath string) int {
	exitFile := scriptPath + ".exit"
	cmd := newBackgroundPowerShell(context.Background(), "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}
	_ = os.WriteFile(exitFile, []byte(fmt.Sprint(code)), 0o644)
	return code
}

// shellExecuteRunAs launches exe with the runas verb, hidden, no wait.
// Returns (r1 != 0, err).
func shellExecuteRunAs(exe, params string) (uintptr, error) {
	verb, _ := windows.UTF16PtrFromString("runas")
	exePtr, _ := windows.UTF16PtrFromString(exe)
	paramPtr, _ := windows.UTF16PtrFromString(params)
	dir, _ := windows.UTF16PtrFromString("")

	var sei shellexecuteinfo
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	sei.fMask = 0 // no wait: completion is signalled via result file
	sei.lpVerb = uintptr(unsafe.Pointer(verb))
	sei.lpFile = uintptr(unsafe.Pointer(exePtr))
	sei.lpParameters = uintptr(unsafe.Pointer(paramPtr))
	sei.lpDirectory = uintptr(unsafe.Pointer(dir))
	sei.nShow = swHide

	r1, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	return r1, callErr
}

type shellexecuteinfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         uintptr
	lpFile         uintptr
	lpParameters   uintptr
	lpDirectory    uintptr
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        uintptr
	hkeyClass      windows.Handle
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

const (
	swHide = 0
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)
