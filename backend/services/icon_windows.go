//go:build windows

package services

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ExtractIconData renders the icon of an .exe/.dll/.ico file as a base64
// data URL (48px PNG) that the webview can show directly. Results are
// memoised per path so the program list renders cheaply.
func ExtractIconData(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("%w: empty icon path", ErrInvalidInput)
	}
	index := 0
	// Icon references are "path[,index]" (registry Icon style).
	if i := strings.LastIndex(path, ","); i > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(path[i+1:])); err == nil && n >= 0 {
			path = strings.TrimSpace(path[:i])
			index = n
		}
	}
	cacheKey := fmt.Sprintf("%s#%d", strings.ToLower(path), index)
	if data, ok := iconCache.Load(cacheKey); ok {
		return data.(string), nil
	}

	// 提取失败(文件无图标资源等)= 无图标,静默返回空数据;
	// 前端回退首字母头像,绑定层不再产生 ERR 日志。
	data, _ := extractIconPNGAt(path, index)
	iconCache.Store(cacheKey, data)
	return data, nil
}

var iconCache sync.Map

var (
	modUser32           = windows.NewLazySystemDLL("user32.dll")
	modGdi32            = windows.NewLazySystemDLL("gdi32.dll")
	procExtractIcons    = modUser32.NewProc("PrivateExtractIconsW")
	procGetIconInfo     = modUser32.NewProc("GetIconInfo")
	procGetDIBits       = modGdi32.NewProc("GetDIBits")
	procGetObject       = modGdi32.NewProc("GetObjectW")
	procDeleteObject    = modGdi32.NewProc("DeleteObject")
	procDeleteDC        = modGdi32.NewProc("DeleteDC")
	procCreateCompatDC  = modGdi32.NewProc("CreateCompatibleDC")
	procGetWindowDC     = modUser32.NewProc("GetWindowDC")
)

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  windows.Handle
	hbmColor windows.Handle
}

type bitmap struct {
	bmType       int32
	bmWidth      int32
	bmHeight     int32
	bmWidthBytes int32
	bmPlanes     uint16
	bmBitsPixel  uint16
	bmBits       unsafe.Pointer
}

type rgbQuad struct{ b, g, r, res byte }

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	header bitmapInfoHeader
	colors [1]rgbQuad // GetDIBits wants the address of the header; palette unused at 32bpp
}

func extractIconPNGAt(path string, index int) (string, error) {
	utf16Path, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", fmt.Errorf("%w: bad icon path: %v", ErrInvalidInput, err)
	}

	const wantSize = 48
	var hIcon windows.Handle
	extracted, _, _ := procExtractIcons.Call(
		uintptr(unsafe.Pointer(utf16Path)),
		uintptr(index), // icon index
		wantSize, wantSize,
		uintptr(unsafe.Pointer(&hIcon)),
		0, // icon id
		1, // extract one
		0, // flags: default
	)
	if extracted == 0 || hIcon == 0 {
		// 文件没有图标资源(如无图标的 exe)—— 正常情况,不是错误。
		return "", nil
	}
	defer procDeleteObject.Call(uintptr(hIcon))

	var ii iconInfo
	if ret, _, _ := procGetIconInfo.Call(uintptr(hIcon), uintptr(unsafe.Pointer(&ii))); ret == 0 {
		return "", fmt.Errorf("GetIconInfo failed for %q", path)
	}
	defer func() {
		if ii.hbmMask != 0 {
			procDeleteObject.Call(uintptr(ii.hbmMask))
		}
		if ii.hbmColor != 0 {
			procDeleteObject.Call(uintptr(ii.hbmColor))
		}
	}()

	source := ii.hbmColor
	if source == 0 {
		// Monochrome icon: mask bitmap is twice the height (AND + XOR).
		source = ii.hbmMask
	}

	var bm bitmap
	if ret, _, _ := procGetObject.Call(uintptr(source), unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); ret == 0 {
		return "", fmt.Errorf("GetObject failed for icon of %q", path)
	}
	width, height := int(bm.bmWidth), int(bm.bmHeight)
	if source == ii.hbmMask {
		height /= 2
	}
	if width <= 0 || height <= 0 {
		return "", fmt.Errorf("icon of %q has invalid dimensions", path)
	}

	screenDC, _, _ := procGetWindowDC.Call(0)
	if screenDC == 0 {
		return "", fmt.Errorf("GetWindowDC failed")
	}
	defer procDeleteDC.Call(screenDC)

	memDC, _, _ := procCreateCompatDC.Call(screenDC)
	if memDC == 0 {
		return "", fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	bi := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(width),
		biHeight:      -int32(height), // top-down
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}
	info := bitmapInfo{header: bi}
	buf := make([]byte, width*height*4)

	infoPtr := uintptr(unsafe.Pointer(&info))
	got, _, _ := procGetDIBits.Call(memDC, uintptr(source), 0, uintptr(height),
		uintptr(unsafe.Pointer(&buf[0])), infoPtr, 0 /* DIB_RGB_COLORS */)
	if got == 0 {
		return "", fmt.Errorf("GetDIBits failed for icon of %q", path)
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		srcRow := buf[y*width*4 : (y+1)*width*4]
		dstRow := img.Pix[y*img.Stride : (y+1)*img.Stride]
		for x := 0; x < width; x++ {
			b, g, r, a := srcRow[x*4], srcRow[x*4+1], srcRow[x*4+2], srcRow[x*4+3]
			dstRow[x*4], dstRow[x*4+1], dstRow[x*4+2], dstRow[x*4+3] = r, g, b, a
		}
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return "", fmt.Errorf("encode icon png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes()), nil
}
