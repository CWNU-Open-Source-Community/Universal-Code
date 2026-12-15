//go:build windows && desktop && wv2runtime.error

package main

import (
	"unsafe"

	wailswindows "github.com/wailsapp/wails/v2/pkg/options/windows"
	"golang.org/x/sys/windows"
)

const (
	dwmSystemBackdropType = 38
	wcaAccentPolicy       = 19
	accentBlurBehind      = 3
	accentAcrylicBlur     = 4
	accentTint            = 0x3a232323
)

var (
	materialDWM          = windows.NewLazySystemDLL("dwmapi.dll")
	materialGDI          = windows.NewLazySystemDLL("gdi32.dll")
	enableBlurBehind     = materialDWM.NewProc("DwmEnableBlurBehindWindow")
	extendMaterialFrame  = materialDWM.NewProc("DwmExtendFrameIntoClientArea")
	createMaterialRegion = materialGDI.NewProc("CreateRectRgn")
	deleteMaterialRegion = materialGDI.NewProc("DeleteObject")
	setComposition       = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowCompositionAttribute")
)

type nativeMaterialWindow struct {
	hwnd       uintptr
	fullscreen bool
}

func ownsMaterialWindow(hwnd uintptr, thread uint32) bool {
	var pid uint32
	owner, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return err == nil && owner == thread && pid == windows.GetCurrentProcessId()
}

func (w nativeMaterialWindow) setBackdrop(mode string) bool {
	// Wails uses ACCENT_ENABLE_BLURBEHIND instead of a system backdrop on
	// builds before Windows 11 22H2. Restore that exact policy on exit.
	if windows.RtlGetVersion().BuildNumber < 22621 {
		switch mode {
		case "default":
			return w.policy(accentBlurBehind, 0)
		case "transparent":
			return w.policy(0, 0)
		case "acrylic":
			return w.policy(accentAcrylicBlur, accentTint)
		default:
			return false
		}
	}
	var backdrop wailswindows.BackdropType
	switch mode {
	case "default", "acrylic":
		backdrop = wailswindows.Acrylic
	case "mica":
		backdrop = wailswindows.Mica
	case "mica-alt":
		backdrop = wailswindows.Tabbed
	case "transparent":
		backdrop = wailswindows.None
	default:
		return false
	}
	return windows.DwmSetWindowAttribute(windows.HWND(w.hwnd), dwmSystemBackdropType,
		unsafe.Pointer(&backdrop), uint32(unsafe.Sizeof(backdrop))) == nil
}

// WCA_ACCENT_POLICY is an optional composition API. Never resolve it at
// startup or rely on its presence for the standard Wails backdrop.
func (w nativeMaterialWindow) policy(state, tint uint32) bool {
	if setComposition.Find() != nil {
		return false
	}
	policy := struct{ state, flags, color, animation uint32 }{state: state, color: tint}
	data := struct {
		attribute uint32
		value     unsafe.Pointer
		size      uintptr
	}{wcaAccentPolicy, unsafe.Pointer(&policy), unsafe.Sizeof(policy)}
	ok, _, _ := setComposition.Call(w.hwnd, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func (w nativeMaterialWindow) setAccent(enable bool) bool {
	if setComposition.Find() != nil || enableBlurBehind.Find() != nil || extendMaterialFrame.Find() != nil ||
		createMaterialRegion.Find() != nil || deleteMaterialRegion.Find() != nil {
		return !enable // No Accent state could have been installed.
	}
	const (
		blurEnable     = 1
		blurRegion     = 2
		blurOnMaximise = 4
	)
	blur := struct {
		flags, enabled uint32
		region         uintptr
		onMaximise     uint32
	}{flags: blurEnable}

	if !enable {
		// Attempt every cleanup even if an earlier operation fails.
		cleared := w.policy(0, 0)
		hr, _, _ := enableBlurBehind.Call(w.hwnd, uintptr(unsafe.Pointer(&blur)))
		return w.extendFrame() && cleared && int32(hr) >= 0
	}

	region, _, _ := createMaterialRegion.Call(0, 0, ^uintptr(0), ^uintptr(0))
	if region == 0 {
		return false
	}
	defer deleteMaterialRegion.Call(region)
	blur.flags |= blurRegion | blurOnMaximise
	blur.enabled, blur.region, blur.onMaximise = 1, region, 1
	hr, _, _ := enableBlurBehind.Call(w.hwnd, uintptr(unsafe.Pointer(&blur)))
	return int32(hr) >= 0 && w.extendFrame() && w.policy(accentAcrylicBlur, accentTint)
}

func (w nativeMaterialWindow) frameMargins() [4]int32 {
	// A negative DWM extension paints a second set of caption buttons over
	// the custom controls. Match the frame Wails restores on WM_ACTIVATE.
	if w.fullscreen {
		return [4]int32{}
	}
	return [4]int32{1, 1, 1, 1}
}

func (w nativeMaterialWindow) extendFrame() bool {
	margins := w.frameMargins()
	hr, _, _ := extendMaterialFrame.Call(w.hwnd, uintptr(unsafe.Pointer(&margins)))
	return int32(hr) >= 0
}
