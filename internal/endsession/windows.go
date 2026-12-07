//go:build windows

package endsession

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	pRegisterClassEx = user32.NewProc("RegisterClassExW")
	pCreateWindowEx  = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pGetMessage      = user32.NewProc("GetMessageW")
	pTranslateMsg    = user32.NewProc("TranslateMessage")
	pDispatchMsg     = user32.NewProc("DispatchMessageW")
	pBlockReason     = user32.NewProc("ShutdownBlockReasonCreate")
	pBlockDestroy    = user32.NewProc("ShutdownBlockReasonDestroy")
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background windows.Handle
	MenuName, ClassName                *uint16
	IconSm                             windows.Handle
}

type msg struct {
	Hwnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

var (
	mu      sync.Mutex
	handler func()
	once    sync.Once
	hwnd    windows.Handle
)

// Watch creates a hidden window and calls onEnd (once) when the session ends. onEnd
// should stop the toys and return; Windows waits for it (up to its own timeout).
func Watch(onEnd func()) error {
	mu.Lock()
	handler = onEnd
	mu.Unlock()
	ready := make(chan error, 1)
	go loop(ready)
	return <-ready
}

func wndProc(h windows.Handle, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmQueryEndSession:
		return 1 // allow the session to end; the work happens on WM_ENDSESSION
	case wmEndSession:
		if wp != 0 { // the session really ends
			reason, _ := windows.UTF16PtrFromString("Stopping the toy")
			pBlockReason.Call(uintptr(h), uintptr(unsafe.Pointer(reason)))
			once.Do(func() {
				mu.Lock()
				f := handler
				mu.Unlock()
				if f != nil {
					f()
				}
			})
			pBlockDestroy.Call(uintptr(h))
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(uintptr(h), uintptr(m), wp, lp)
	return r
}

func loop(ready chan<- error) {
	runtime.LockOSThread() // the window belongs to this thread
	var inst windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &inst); err != nil {
		ready <- err
		return
	}
	name, _ := windows.UTF16PtrFromString("LoveThunderEndSession")
	wc := wndClassEx{WndProc: windows.NewCallback(wndProc), Instance: inst, ClassName: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- err
		return
	}
	// a top-level window that is never shown: message-only windows get no session broadcasts
	h, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)),
		0, 0, 0, 0, 0, 0, 0, uintptr(inst), 0)
	if h == 0 {
		ready <- err
		return
	}
	mu.Lock()
	hwnd = windows.Handle(h)
	mu.Unlock()
	ready <- nil
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// window returns the hidden window (for tests).
func window() (windows.Handle, error) {
	mu.Lock()
	defer mu.Unlock()
	if hwnd == 0 {
		return 0, errors.New("not watching")
	}
	return hwnd, nil
}
