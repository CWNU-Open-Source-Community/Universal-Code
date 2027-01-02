//go:build windows && desktop && wv2runtime.error

package main

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailswindows "github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

func TestWindowMaterialKeepsWailsFramelessCaption(t *testing.T) {
	window := nativeMaterialWindow{}
	if got := window.frameMargins(); got != [4]int32{1, 1, 1, 1} {
		t.Fatalf("normal Accent frame must match Wails on activation: %v", got)
	}
	window.fullscreen = true
	if got := window.frameMargins(); got != [4]int32{} {
		t.Fatalf("fullscreen frame must stay hidden: %v", got)
	}
}

func TestWindowMaterialOnHiddenWindowsHost(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user32 := windows.NewLazySystemDLL("user32.dll")
	class := windows.StringToUTF16Ptr("STATIC")
	const (
		noRedirectionBitmap = 0x00200000
		overlappedWindow    = 0x00cf0000
	)
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(noRedirectionBitmap,
		uintptr(unsafe.Pointer(class)), 0, overlappedWindow, 0, 0, 160, 80, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatalf("create hidden window: %v", err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	thread := windows.GetCurrentThreadId()
	if !ownsMaterialWindow(hwnd, thread) || ownsMaterialWindow(hwnd, thread+1) || ownsMaterialWindow(0, thread) {
		t.Fatal("window ownership check did not isolate the UI thread")
	}
	if _, err := sharedBrowserParent(thread); err == nil {
		t.Fatal("the material lookup selected a window with a different class")
	}

	if windows.RtlGetVersion().BuildNumber < 22621 {
		t.Skip("DWM system backdrops require Windows 11 22H2")
	}
	var backdrop wailswindows.BackdropType
	readBackdrop := func() error {
		return windows.DwmGetWindowAttribute(windows.HWND(hwnd), dwmSystemBackdropType,
			unsafe.Pointer(&backdrop), uint32(unsafe.Sizeof(backdrop)))
	}
	if err := readBackdrop(); err != nil {
		t.Skipf("DWM backdrop readback unavailable: %v", err)
	}
	state := windowMaterialState{actual: "default"}
	window := nativeMaterialWindow{hwnd: hwnd}
	for i, step := range []struct {
		mode string
		want wailswindows.BackdropType
	}{
		{"accent", wailswindows.None},
		{"mica", wailswindows.Mica},
		{"mica-alt", wailswindows.Tabbed},
		{"acrylic", wailswindows.Acrylic},
		{"transparent", wailswindows.None},
		{"default", wailswindows.Acrylic},
	} {
		actual := state.apply(window, strconv.Itoa(i+1), step.mode)
		want := step.want
		if step.mode == "accent" && actual == "acrylic" {
			want = wailswindows.Acrylic // Optional Accent API is unavailable.
		} else if actual != step.mode {
			t.Fatalf("requested %q, applied %q", step.mode, actual)
		}
		if err := readBackdrop(); err != nil || backdrop != want {
			t.Fatalf("%s: DWM backdrop %d, want %d, err %v", actual, backdrop, want, err)
		}
		t.Logf("%s applied %s, DWM backdrop %d", step.mode, actual, backdrop)
	}
}

// This opt-in smoke test runs the production Wails message loop and WebView2
// with a temporary profile. Run separately with the production build tag.
func TestWindowMaterialProductionEvents(t *testing.T) {
	if os.Getenv("UNIVERSAL_CODE_TEST_MATERIAL_WEBVIEW") != "1" {
		t.Skip("requires the Wails production runtime and WebView2")
	}
	home := t.TempDir()
	t.Setenv("UNIVERSAL_CODE_HOME", home)
	_, dispatcher, closeUI, err := prepareSharedBrowser(home)
	if err != nil {
		t.Fatal(err)
	}
	defer closeUI()
	const page = `<!DOCTYPE html><html><head></head><body><script>
		window.addEventListener("DOMContentLoaded", () => {
			const modes = ["accent", "mica", "mica-alt", "acrylic", "transparent", "default"];
			const results = [];
			const send = () => window.runtime.EventsEmit("universal-code:window-material",
				String(results.length + 1), modes[results.length]);
			const verifyCompact = async () => {
				const atSize = async (w, h) => {
					for (let i = 0; i < 60; i++) {
						const current = await window.runtime.WindowGetSize();
						if (Math.abs(current.w - w) <= 1 && Math.abs(current.h - h) <= 1) return true;
						await new Promise(resolve => setTimeout(resolve, 32));
					}
					return false;
				};
				const original = await window.runtime.WindowGetSize();
				window.runtime.EventsEmit("universal-code:window-compact", "1", true);
				const folded = await atSize(84, 344);
				window.runtime.EventsEmit("universal-code:window-compact", "2", false);
				const restored = await atSize(original.w, original.h);
				window.runtime.EventsEmit("probe-result", folded && restored
					? results.join(" ") : "compact=" + folded + " restored=" + restored);
			};
			window.runtime.EventsOn("universal-code:window-material-applied", (id, mode) => {
				results.push(id + "=" + mode);
				if (results.length === modes.length) verifyCompact();
				else send();
			});
			send();
		});
	</script></body></html>`
	result := make(chan string, 1)
	err = wails.Run(&options.App{
		Title: "Window material probe", Width: 512, Height: 600, StartHidden: true, Frameless: true,
		MinWidth: desktopMinWidth, MinHeight: desktopMinHeight,
		BackgroundColour: options.NewRGBA(0, 0, 0, 0),
		Windows:          desktopWindowsOptions(),
		AssetServer:      &assetserver.Options{Assets: fstest.MapFS{"index.html": {Data: []byte(page)}}},
		OnStartup: func(ctx context.Context) {
			timeout := time.AfterFunc(15*time.Second, func() { wailsruntime.Quit(ctx) })
			wailsruntime.EventsOnce(ctx, "probe-result", func(data ...any) {
				timeout.Stop()
				result <- data[0].(string)
				wailsruntime.Quit(ctx)
			})
			registerWindowEvents(ctx, dispatcher)
		},
		OnShutdown: func(ctx context.Context) { wailsruntime.EventsOff(ctx, windowMaterialEvent, windowCompactEvent) },
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-result:
		t.Log(got)
		want := "1=accent 2=mica 3=mica-alt 4=acrylic 5=transparent 6=default"
		if windows.RtlGetVersion().BuildNumber < 22621 {
			// Older Windows builds do not expose the system Mica backdrops.
			want = "1=accent 2=acrylic 3=acrylic 4=acrylic 5=transparent 6=default"
		}
		if got != want && got != strings.Replace(want, "1=accent", "1=acrylic", 1) {
			t.Fatalf("unexpected native replies: %s", got)
		}
	default:
		t.Fatal("WebView2 did not acknowledge the native material events")
	}
}
