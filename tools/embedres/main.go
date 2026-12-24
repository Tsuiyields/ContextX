// embedres: injects a compiled .res (COFF resource) into a PE exe via the
// Win32 BeginUpdateResource/UpdateResource API. Zero external deps.
//
// Usage: embedres.exe <target.exe> <res.res>
// The .res is parsed as a sequence of resource records and each is passed to
// UpdateResourceW with its (type, name, lang).
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// arena keeps wide-string buffers alive until UpdateResource completes
// (Go GC may otherwise collect slices allocated inside the parse loop).
var arena [][]uint16

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: embedres <exe> <res.res>")
		os.Exit(2)
	}
	exePath, resPath := os.Args[1], os.Args[2]
	data, err := os.ReadFile(resPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read res:", err)
		os.Exit(1)
	}

	exePtr, _ := windows.UTF16PtrFromString(exePath)
	hProc, _, err := procBeginUpdateResourceW.Call(uintptr(unsafe.Pointer(exePtr)), 0)
	if hProc == 0 {
		fmt.Fprintln(os.Stderr, "begin update:", err)
		os.Exit(1)
	}
	h := windows.Handle(hProc)
	ok := true
	defer func() {
		discard := uintptr(1)
		if ok {
			discard = 0
		}
		r1, _, err := procEndUpdateResourceW.Call(uintptr(h), discard)
		if r1 == 0 {
			fmt.Fprintln(os.Stderr, "end update (commit) failed:", err)
		} else if !ok {
			fmt.Fprintln(os.Stderr, "changes discarded")
		}
	}()

	// RES format: sequence of records. Each record header (ordinal fields):
	//   DataSize, HeaderSize, TYPE, NAME, DataVersion, MemoryFlags,
	//   LanguageId, Version, Characteristics
	// TYPE/NAME: either ordinal (high bit set) or null-terminated UTF-16.
	type rec struct {
		typ, name uintptr
		lang      uint16
		data      []byte
	}
	var recs []rec
	off := 0
	for off < len(data) {
		if off+32 > len(data) {
			break
		}
		dataSize := binary.LittleEndian.Uint32(data[off:])
		headerSize := binary.LittleEndian.Uint32(data[off+4:])
		if headerSize < 32 || int(off)+int(headerSize) > len(data) {
			break
		}
		if dataSize == 0 {
			// rc.exe padding record (type 0 / name 0) — skip
			off += int(headerSize)
			continue
		}
		p := off + 8
		typ, np := readField(data, p)
		name, np2 := readField(data, np)
		// after TYPE,NAME: DataVersion(4), MemoryFlags(2), LanguageId(2), Version(4), Characteristics(4)
		lang := binary.LittleEndian.Uint16(data[np2+6:])
		body := data[off+int(headerSize) : off+int(headerSize)+int(dataSize)]
		recs = append(recs, rec{typ, name, lang, body})
		off += int(headerSize) + int(dataSize)
		// records are DWORD-aligned
		if off%4 != 0 {
			off += 4 - off%4
		}
	}
	if len(recs) == 0 {
		fmt.Fprintln(os.Stderr, "no resource records parsed")
		ok = false
		os.Exit(1)
	}
	for _, r := range recs {
		err := updateResource(h, r.typ, r.name, r.lang, r.data)
		if err != nil {
			fmt.Fprintln(os.Stderr, "update resource:", err)
			ok = false
			os.Exit(1)
		}
	}
	// Remove pre-existing VERSION/GROUP_ICON/ICON resources that are not in
	// our injected set (the Go linker may plant an empty placeholder VERSION
	// that makes GetFileVersionInfo return blanks). Enumerate the CURRENT
	// exe first so we only delete ids that actually exist.
	keep := map[[3]uintptr]bool{}
	for _, r := range recs {
		keep[[3]uintptr{r.typ, r.name, uintptr(r.lang)}] = true
	}
	existing := enumerateResources(exePath, []uintptr{16, 14, 3})
	for _, e := range existing {
		if keep[e] {
			continue
		}
		// delete (nil data) — must exist since we enumerated it
		procUpdateResourceW.Call(uintptr(h), e[0], e[1], e[2], 0, 0)
	}
	fmt.Printf("injected %d resource records into %s\n", len(recs), exePath)
}

// readField reads TYPE or NAME from a RES record header.
// RES format: 0xFFFF followed by a WORD ordinal, OR a NUL-terminated wide
// string. Returns a MAKEINTRESOURCE-compatible uintptr for ordinals.
func readField(b []byte, p int) (uintptr, int) {
	if p+2 > len(b) {
		return 0, p
	}
	w := binary.LittleEndian.Uint16(b[p:])
	if w == 0xFFFF {
		// ordinal escape: next WORD is the resource type/id
		ord := binary.LittleEndian.Uint16(b[p+2:])
		return uintptr(ord), p + 4
	}
	// wide string, NUL terminated
	end := p
	for end+1 < len(b) {
		if b[end] == 0 && b[end+1] == 0 {
			break
		}
		end += 2
	}
	ws := make([]uint16, (end-p)/2+1)
	for i := range ws[:len(ws)-1] {
		ws[i] = binary.LittleEndian.Uint16(b[p+i*2:])
	}
	ws[len(ws)-1] = 0
	arena = append(arena, ws)
	return uintptr(unsafe.Pointer(&arena[len(arena)-1][0])), end + 2
}

var (
	kernel32                   = windows.NewLazySystemDLL("kernel32.dll")
	procBeginUpdateResourceW   = kernel32.NewProc("BeginUpdateResourceW")
	procUpdateResourceW        = kernel32.NewProc("UpdateResourceW")
	procEndUpdateResourceW     = kernel32.NewProc("EndUpdateResourceW")
	procLoadLibraryExW         = kernel32.NewProc("LoadLibraryExW")
	procFreeLibrary            = kernel32.NewProc("FreeLibrary")
	procEnumResourceNamesW     = kernel32.NewProc("EnumResourceNamesW")
	procEnumResourceLanguagesW = kernel32.NewProc("EnumResourceLanguagesW")
)

const loadLibraryAsDatafile = 0x00000002

// enumerateResources lists (type, name, lang) triples for the given ordinal
// types in a PE file by loading it as a datafile.
func enumerateResources(exePath string, types []uintptr) [][3]uintptr {
	p, _ := windows.UTF16PtrFromString(exePath)
	hMod, _, _ := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(p)), 0, loadLibraryAsDatafile)
	if hMod == 0 {
		return nil
	}
	defer procFreeLibrary.Call(hMod)
	var out [][3]uintptr
	for _, rt := range types {
		typeLangCb := syscall.NewCallback(func(hM uintptr, t, n, l uintptr) uintptr {
			out = append(out, [3]uintptr{t, n, l})
			return 1
		})
		nameCb := syscall.NewCallback(func(hM uintptr, lpszType, lpszName, lParam uintptr) uintptr {
			procEnumResourceLanguagesW.Call(hM, lpszType, lpszName, typeLangCb, 0)
			return 1
		})
		procEnumResourceNamesW.Call(hMod, rt, nameCb, 0)
	}
	return out
}

func updateResource(h windows.Handle, typ, name uintptr, lang uint16, data []byte) error {
	var dataPtr unsafe.Pointer
	if len(data) > 0 {
		dataPtr = unsafe.Pointer(&data[0])
	}
	r1, _, err := procUpdateResourceW.Call(uintptr(h), typ, name, uintptr(lang), uintptr(dataPtr), uintptr(len(data)))
	if r1 == 0 {
		return err
	}
	return nil
}

// deleteResourceAll removes resources of a type under common ids/langs that
// are not in the injected set (keyed by type+name).
func deleteResourceAll(h windows.Handle, rt uintptr, keep map[[2]uintptr]bool) {
	for _, id := range []uintptr{1, 2, 3, 101, 102, 103, 104, 105, 106, 107, 108} {
		if keep[[2]uintptr{rt, id}] {
			continue
		}
		for _, lang := range []uint16{0x0409, 0x0000, 0x0804} {
			// data=nil deletes the resource; errors for non-existent ids are expected
			procUpdateResourceW.Call(uintptr(h), rt, id, uintptr(lang), 0, 0)
		}
	}
}
