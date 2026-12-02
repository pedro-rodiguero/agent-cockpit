package main

import (
	"os"
	"path/filepath"
	"unsafe"

	"github.com/pedro-rodiguero/agent-cockpit/internal/winres"
	"golang.org/x/sys/windows"
)

var (
	kernel32                        = windows.NewLazySystemDLL("kernel32.dll")
	user32                          = windows.NewLazySystemDLL("user32.dll")
	procGetConsoleWindow            = kernel32.NewProc("GetConsoleWindow")
	procSetConsoleTitleW            = kernel32.NewProc("SetConsoleTitleW")
	procGetLargestConsoleWindowSize = kernel32.NewProc("GetLargestConsoleWindowSize")
	procSetConsoleScreenBufferSize  = kernel32.NewProc("SetConsoleScreenBufferSize")
	procSetConsoleWindowInfo        = kernel32.NewProc("SetConsoleWindowInfo")
	procSetCurrentConsoleFontEx     = kernel32.NewProc("SetCurrentConsoleFontEx")
	procGetModuleHandleW            = kernel32.NewProc("GetModuleHandleW")
	procLoadImageW                  = user32.NewProc("LoadImageW")
	procSendMessageW                = user32.NewProc("SendMessageW")
	procGetSystemMetrics            = user32.NewProc("GetSystemMetrics")
	procGetDpiForWindow             = user32.NewProc("GetDpiForWindow")
	procGetWindowRect               = user32.NewProc("GetWindowRect")
	procSetWindowPos                = user32.NewProc("SetWindowPos")
)

const (
	imageIcon      = 1
	wmSetIcon      = 0x0080
	iconSmall      = 0
	iconBig        = 1
	smCxScreen     = 0
	smCyScreen     = 1
	smCxIcon       = 11
	smCxSmIcon     = 49
	swpNoSize      = 0x0001
	swpNoZOrder    = 0x0004
	dwmUseDarkMode = 20 // DWMWA_USE_IMMERSIVE_DARK_MODE
	fontModernTT   = 0x36
	fontNormal     = 400
	windowShare    = 80 // percent of the largest console window that fits the screen
	windowMaxCols  = 200
	windowMaxRows  = 60
	windowFontPx   = 16 // at 96 dpi
	windowTitle    = "Agent Cockpit"
)

type consoleFontInfoEx struct {
	size       uint32
	font       uint32
	fontSize   windows.Coord
	fontFamily uint32
	fontWeight uint32
	faceName   [32]uint16
}

// setupWindow turns the console window cockpit was started in into the app's window: its icon and title,
// a dark title bar, a font and a size that fill most of the screen, with no scrollback. The Start menu
// shortcut starts cockpit this way, in a console host of its own (conhost.exe) rather than a Windows
// Terminal tab. Each step is cosmetic, so one that fails is skipped.
func setupWindow() {
	hwnd, _, _ := procGetConsoleWindow.Call()
	if hwnd == 0 {
		return
	}
	title, _ := windows.UTF16PtrFromString(windowTitle)
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(title)))
	for _, which := range []struct{ kind, metric uintptr }{{iconBig, smCxIcon}, {iconSmall, smCxSmIcon}} {
		px, _, _ := procGetSystemMetrics.Call(which.metric)
		if icon, err := loadAppIcon(int(px)); err == nil {
			procSendMessageW.Call(hwnd, wmSetIcon, which.kind, icon)
		}
	}
	dark := int32(1)
	_ = windows.DwmSetWindowAttribute(windows.HWND(hwnd), dwmUseDarkMode, unsafe.Pointer(&dark), 4)

	out, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil {
		return
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	font := consoleFontInfoEx{fontFamily: fontModernTT, fontWeight: fontNormal}
	font.size = uint32(unsafe.Sizeof(font))
	font.fontSize.Y = int16(windowFontPx * int(dpi) / 96)
	copy(font.faceName[:31], windows.StringToUTF16(fontFace()))
	procSetCurrentConsoleFontEx.Call(uintptr(out), 0, uintptr(unsafe.Pointer(&font)))

	// The largest window depends on the font, so it is asked after the font is set.
	largest, _, _ := procGetLargestConsoleWindowSize.Call(uintptr(out))
	cols := min(windowMaxCols, int(int16(largest&0xffff))*windowShare/100)
	rows := min(windowMaxRows, int(int16(largest>>16))*windowShare/100)
	if cols < 80 || rows < 24 {
		return
	}
	// The window may never be larger than the buffer: shrink it, size the buffer, then grow it back.
	tiny := windows.SmallRect{Right: 1, Bottom: 1}
	procSetConsoleWindowInfo.Call(uintptr(out), 1, uintptr(unsafe.Pointer(&tiny)))
	procSetConsoleScreenBufferSize.Call(uintptr(out), uintptr(uint32(uint16(cols))|uint32(uint16(rows))<<16))
	full := windows.SmallRect{Right: int16(cols - 1), Bottom: int16(rows - 1)}
	procSetConsoleWindowInfo.Call(uintptr(out), 1, uintptr(unsafe.Pointer(&full)))
	center(hwnd)
}

// fontFace is Cascadia Mono when Windows has it (Windows 11 does), which draws the dashboard's symbols,
// and Consolas, which every Windows has, otherwise.
func fontFace() string {
	if _, err := os.Stat(filepath.Join(os.Getenv("WINDIR"), "Fonts", "CascadiaMono.ttf")); err == nil {
		return "Cascadia Mono"
	}
	return "Consolas"
}

func center(hwnd uintptr) {
	var r windows.Rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := max(0, (int32(sw)-(r.Right-r.Left))/2)
	y := max(0, (int32(sh)-(r.Bottom-r.Top))/2)
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder)
}

// loadAppIcon loads the program's icon, from its own resources, at px pixels square.
func loadAppIcon(px int) (uintptr, error) {
	module, _, err := procGetModuleHandleW.Call(0)
	if module == 0 {
		return 0, err
	}
	icon, _, err := procLoadImageW.Call(module, winres.IconID, imageIcon, uintptr(px), uintptr(px), 0)
	if icon == 0 {
		return 0, err
	}
	return icon, nil
}
