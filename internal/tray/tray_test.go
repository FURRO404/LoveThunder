package tray

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"strings"
	"testing"
)

func TestPNG(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(PNG(64)))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("size %v", b)
	}
	// corner transparent, heart body pink, bolt yellow
	if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
		t.Errorf("corner alpha %d, want 0", a)
	}
	if r, g, _, a := img.At(14, 24).RGBA(); a>>8 != 0xff || r>>8 != 0xe0 || g>>8 != 0x45 {
		t.Errorf("heart pixel %v", img.At(14, 24))
	}
	if r, g, _, a := img.At(33, 28).RGBA(); a>>8 != 0xff || r>>8 != 0xff || g>>8 != 0xd1 {
		t.Errorf("bolt pixel %v", img.At(33, 28))
	}
}

func TestICO(t *testing.T) {
	sizes := []int{16, 32, 48}
	b := ICO(sizes...)
	le := binary.LittleEndian
	if le.Uint16(b[0:]) != 0 || le.Uint16(b[2:]) != 1 || int(le.Uint16(b[4:])) != len(sizes) {
		t.Fatalf("bad header % x", b[:6])
	}
	end := 0
	for i, s := range sizes {
		e := b[6+16*i:]
		if int(e[0]) != s || int(e[1]) != s || le.Uint16(e[6:]) != 32 {
			t.Errorf("entry %d: % x", i, e[:16])
		}
		n, off := int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
		if want := 40 + s*s*4 + ((s+31)/32)*4*s; n != want {
			t.Errorf("entry %d: size %d, want %d", i, n, want)
		}
		bmp := b[off:]
		if le.Uint32(bmp) != 40 || int(int32(le.Uint32(bmp[4:]))) != s || int(int32(le.Uint32(bmp[8:]))) != 2*s {
			t.Errorf("entry %d: bad BITMAPINFOHEADER % x", i, bmp[:16])
		}
		end = off + n
	}
	if end != len(b) {
		t.Errorf("file is %d bytes, entries end at %d", len(b), end)
	}
}

func TestStatusLines(t *testing.T) {
	cases := []struct {
		s             Status
		wt, toy, tool string
	}{
		{Status{}, "War Thunder: not connected", "Toy: not reachable", "Love Thunder - WT off, toy off"},
		{Status{WTConnected: true, ToyMock: true}, "War Thunder: connected", "Toy: dry-run (no toy)", "Love Thunder - WT on, toy dry-run"},
		{Status{WTConnected: true, InBattle: true, ToyOK: true, Toys: 1}, "War Thunder: connected, in battle", "Toy: connected, 1 toy", "Love Thunder - WT on, toy on"},
		{Status{ToyOK: true, Toys: 2, Stopped: true}, "War Thunder: not connected", "Toy: connected, 2 toys", "Love Thunder - WT off, toy on, STOPPED"},
	}
	for _, c := range cases {
		if got := c.s.WTLine(); got != c.wt {
			t.Errorf("%+v WTLine = %q, want %q", c.s, got, c.wt)
		}
		if got := c.s.ToyLine(); got != c.toy {
			t.Errorf("%+v ToyLine = %q, want %q", c.s, got, c.toy)
		}
		if got := c.s.Tooltip(); got != c.tool {
			t.Errorf("%+v Tooltip = %q, want %q", c.s, got, c.tool)
		}
	}
	if !strings.Contains(StopLine, "STOPPED") {
		t.Error("StopLine")
	}
}

func TestUpdateLine(t *testing.T) {
	if got := (Status{Update: "v1.2.0"}).UpdateLine(); got != "Update available: v1.2.0 (see the panel)" {
		t.Fatal(got)
	}
}
