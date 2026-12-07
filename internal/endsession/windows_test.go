//go:build windows

package endsession

import (
	"testing"
	"time"
)

func TestEndSessionCallsHandler(t *testing.T) {
	called := make(chan struct{}, 1)
	if err := Watch(func() { called <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	h, err := window()
	if err != nil {
		t.Fatal(err)
	}
	send := user32.NewProc("SendMessageW")
	if r, _, _ := send.Call(uintptr(h), wmQueryEndSession, 0, 0); r != 1 {
		t.Fatalf("WM_QUERYENDSESSION answered %d, want 1", r)
	}
	send.Call(uintptr(h), wmEndSession, 0, 0) // session goes on: no call
	select {
	case <-called:
		t.Fatal("called although the session did not end")
	default:
	}
	send.Call(uintptr(h), wmEndSession, 1, 0)
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("handler not called on WM_ENDSESSION")
	}
}
