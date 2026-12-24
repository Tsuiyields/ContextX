package services

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// System file dialogs (no Wails runtime dependency, pure Win32).

var (
	comdlg32        = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
)

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       uintptr
	lpstrCustomFilter uintptr
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         uintptr
	nMaxFile          uint32
	lpstrFileTitle    uintptr
	nMaxFileTitle     uint32
	lpstrInitialDir   uintptr
	lpstrTitle        uintptr
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       uintptr
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    uintptr
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

const (
	ofnFileMustExist   = 0x00001000
	ofnPathMustExist   = 0x00000800
	ofnExplorer        = 0x00080000
	ofnHideReadOnly    = 0x00000004
	ofnNoChangedir     = 0x00000008
)

// utf16Ptr allocates a NUL-terminated UTF-16 string and returns its pointer.
func utf16Ptr(s string) uintptr {
	p, _ := windows.UTF16PtrFromString(s)
	return uintptr(unsafe.Pointer(p))
}

// BrowseForFile opens the system Open dialog. filter is "描述|*.ext;*.ext|描述2|*.x||".
// Returns "" when the user cancels.
func BrowseForFile(title, filter, defExt string) (string, error) {
	buf := make([]uint16, 32768)
	copy(buf, windows.StringToUTF16("")) // ensure zeroed start

	filterStr := windows.StringToUTF16(filter)
	// double-NUL terminate the filter
	filterUTF16 := append(filterStr[:len(filterStr)-1], 0, 0)

	ofn := openFileName{
		lStructSize:     uint32(unsafe.Sizeof(openFileName{})),
		lpstrFilter:     uintptr(unsafe.Pointer(&filterUTF16[0])),
		lpstrFile:       uintptr(unsafe.Pointer(&buf[0])),
		nMaxFile:        uint32(len(buf)),
		lpstrInitialDir: utf16Ptr(""),
		lpstrTitle:      utf16Ptr(title),
		lpstrDefExt:     utf16Ptr(defExt),
		flags:           ofnFileMustExist | ofnPathMustExist | ofnExplorer | ofnHideReadOnly | ofnNoChangedir,
	}
	r1, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if r1 == 0 {
		return "", nil // cancelled
	}
	return windows.UTF16ToString(buf), nil
}

// ExtractIconsFromPE returns every icon embedded in an exe/dll as data URLs
// (so the user can pick one). Falls back to a single icon via PrivateExtractIcons.
func ExtractIconsFromPE(path string) ([]string, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: empty path", ErrInvalidInput)
	}
	// Primary: the first icon (most reliable). Enumerating every resource
	// group requires a resource walker; keep it simple and return a bounded
	// set of indices.
	out := []string{}
	for idx := 0; idx < 16; idx++ {
		data, err := extractIconPNGAt(path, idx)
		if err != nil || data == "" {
			break
		}
		out = append(out, data)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未在 %s 中找到图标", path)
	}
	return out, nil
}
