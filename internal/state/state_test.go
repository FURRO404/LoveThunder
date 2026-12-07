package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "LoveThunder", "state.json")
	s, err := Open(p)
	if err != nil || s.Get().NoticeAccepted != 0 {
		t.Fatalf("fresh: %v %+v", err, s.Get())
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := s.Update(func(d *Data) { d.NoticeAccepted = 1; d.UpdateChecked = now }); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(p)
	if err != nil || s2.Get().NoticeAccepted != 1 || !s2.Get().UpdateChecked.Equal(now) {
		t.Fatalf("reload: %v %+v", err, s2.Get())
	}
	os.WriteFile(p, []byte("{oops"), 0o600)
	if s3, err := Open(p); err == nil || s3.Get().NoticeAccepted != 0 {
		t.Fatal("broken file must give empty data and an error")
	}
	var mem Store
	if err := mem.Update(func(d *Data) { d.NoticeAccepted = 2 }); err != nil || mem.Get().NoticeAccepted != 2 {
		t.Fatal("in-memory store")
	}
}
