//go:build windows

package tray

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestNotifyIconDataSize(t *testing.T) {
	got := unsafe.Sizeof(notifyIconDataW{})
	var want uintptr
	switch runtime.GOARCH {
	case "amd64":
		want = 976
	case "386":
		want = 956
	default:
		t.Skipf("skipping struct size check for GOARCH=%s", runtime.GOARCH)
	}
	if got != want {
		t.Fatalf("notifyIconDataW size = %d, want %d (GOARCH=%s)", got, want, runtime.GOARCH)
	}
}

func TestNotifyNilAndStoppedSafe(t *testing.T) {
	var nilCtrl *Controller
	nilCtrl.Notify("CraftDeck", "msg")
	(&Controller{}).Notify("CraftDeck", "msg")
}

func TestWMTrayQuitTriggersOnQuit(t *testing.T) {
	quitCh := make(chan struct{})
	ctrl := Start("CraftDeck Test", Callbacks{
		OnQuit: func() {
			close(quitCh)
		},
	})
	defer func() {
		ctrl.Stop()
		activeMu.Lock()
		if active == ctrl {
			active = nil
		}
		activeMu.Unlock()
	}()

	procFindWindowW := user32.NewProc("FindWindowW")
	className, err := windows.UTF16PtrFromString("CraftDeckTrayWindowClass")
	if err != nil {
		t.Fatalf("UTF16PtrFromString: %v", err)
	}

	var hwnd uintptr
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		hwnd, _, _ = procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
		if hwnd != 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if hwnd == 0 {
		t.Fatal("timed out waiting for CraftDeckTrayWindowClass window")
	}

	if ret, _, callErr := procPostMessageW.Call(hwnd, WMTrayQuit, 0, 0); ret == 0 {
		t.Fatalf("PostMessageW(WMTrayQuit) failed: %v", callErr)
	}

	select {
	case <-quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnQuit callback after WMTrayQuit")
	}
}
