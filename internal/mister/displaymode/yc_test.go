package displaymode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Measured on a SuperStation One with Menu 20261010 (NTSC, 640x240, 60.1 Hz,
// 25 MHz video clock). Main logged: Calculated YC parameters for 'MENU_60.1':
// NTSC PHASE_INC=157428344209, COLORBURST_START=25, COLORBURST_END=87, and
// Sending YC config to FPGA: 0x01.
var ss1Menu = videoInfo{res: 1, width: 640, vtime: 1664202, ptime: 5120, frameClocks: 416056}

func TestComputeYCMatchesMainOnSS1(t *testing.T) {
	p, err := computeYC(ss1Menu, 2, 0, "MENU", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Key != "MENU_60.1" || p.Standard != "NTSC" || p.PhaseInc != 157428344209 ||
		p.BurstStart != 25 || p.BurstEnd != 87 || p.Config != 0x01 || p.Subcarrier != 0 || p.Override {
		t.Fatalf("got %+v", p)
	}
}

func TestComputeYCModes(t *testing.T) {
	cvbs, _ := computeYC(ss1Menu, 3, 0, "MENU", nil)
	if cvbs.Config != 0x03 {
		t.Fatalf("cvbs config = %#x", cvbs.Config)
	}
	sub, _ := computeYC(ss1Menu, 4, 0, "MENU", nil)
	if sub.Config != 0 || sub.Subcarrier != 1 {
		t.Fatalf("subcarrier = %+v", sub)
	}
	pal60, _ := computeYC(ss1Menu, 2, 1, "MENU", nil)
	if pal60.Config != 0x05 || pal60.Standard != "PAL60" || pal60.Key != "MENU_60.1s" {
		t.Fatalf("pal60 = %+v", pal60)
	}
	palm, _ := computeYC(ss1Menu, 2, 2, "MENU", nil)
	if palm.Key != "MENU_60.1m" || palm.Standard != "PAL-M" {
		t.Fatalf("pal-m = %+v", palm)
	}
	pal := ss1Menu
	pal.vtime = 1996800 // 50.08 Hz
	pal.frameClocks = 499200
	pp, _ := computeYC(pal, 2, 0, "MENU", nil)
	if pp.Standard != "PAL" || pp.Config != 0x05 || pp.Key != "MENU_50.1" {
		t.Fatalf("pal = %+v", pp)
	}
	if _, err := computeYC(ss1Menu, 0, 0, "MENU", nil); err == nil {
		t.Fatal("rgb must not use the encoder")
	}
	if _, err := computeYC(videoInfo{}, 2, 0, "MENU", nil); err == nil {
		t.Fatal("unmeasured video must be rejected")
	}
}

func TestComputeYCNESClockRatio(t *testing.T) {
	// CLK_VIDEO = 12 * 3.579545 MHz.
	v := videoInfo{res: 1, width: 256, vtime: 1663925, ptime: 4766, frameClocks: 714745}
	p, err := computeYC(v, 2, 0, "NES", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.PhaseInc != divRound(1<<40, 12) {
		t.Fatalf("phase = %d", p.PhaseInc)
	}
}

func TestComputeYCOverride(t *testing.T) {
	overrides := []ycOverride{{"MENU_59.8", 1}, {"menu_60.1", 145620875904}, {"MENU_60.1", 2}}
	p, _ := computeYC(ss1Menu, 2, 0, "MENU", overrides)
	if !p.Override || p.PhaseInc != 145620875904 {
		t.Fatalf("override = %+v", p)
	}
}

func TestComputeYCOldFramework(t *testing.T) {
	v := videoInfo{res: 1, width: 640, vtime: 1664202, ptime: 5120, ctime: 10240}
	p, err := computeYC(v, 2, 0, "MENU", nil)
	if err != nil {
		t.Fatal(err)
	}
	// CLK_VIDEO = ctime*100/ptime = 200 MHz; (3.579545/200) * 2^40.
	if p.PhaseInc != uint64(int64(float64(float32(3.579545))/200*1099511627776))&0xFFFFFFFFFF {
		t.Fatalf("phase = %d", p.PhaseInc)
	}
}

func TestYCWords(t *testing.T) {
	p, _ := computeYC(ss1Menu, 2, 0, "MENU", nil)
	w := p.words()
	phase := uint64(w[1]) | uint64(w[2])<<16 | uint64(w[3])<<32
	burst := uint32(w[4]) | uint32(w[5])<<16
	if len(w) != 7 || w[0] != 1 || phase != p.PhaseInc || burst != 25<<10|87 || w[6] != 0 {
		t.Fatalf("words = %v", w)
	}
}

func TestParseVideoInfoOrder(t *testing.T) {
	var w [20]uint16
	w[0] = 0x101
	w[1], w[2] = 640, 0
	w[7], w[8] = uint16(1664202&0xFFFF), uint16(1664202>>16)
	w[9], w[10] = 5120, 0
	w[13], w[14] = 7, 0
	w[18], w[19] = uint16(416056&0xFFFF), uint16(416056>>16)|0xFF00
	v := parseVideoInfo(w)
	if !v.interlaced() || v.width != 640 || v.vtime != 1664202 || v.ptime != 5120 || v.ctime != 7 || v.frameClocks != 416056 {
		t.Fatalf("got %+v", v)
	}
}

func TestReadYCOverridesAndSettings(t *testing.T) {
	dir := t.TempDir()
	yc := filepath.Join(dir, "yc.txt")
	os.WriteFile(yc, []byte("NES_60.1=12\nMENU_59.8=196786767482\nmenu_60.1=99\nbad line\n"), 0600)
	got := readYCOverrides(yc, "MENU")
	if len(got) != 2 || got[0].key != "MENU_59.8" || got[1].phase != 99 {
		t.Fatalf("overrides = %+v", got)
	}
	ini := filepath.Join(dir, "MiSTer.ini")
	os.WriteFile(ini, []byte("[MiSTer]\nvga_mode=svideo\nntsc_mode=0\n[Menu]\nfb_terminal=2\n[MiSTerVisionFramebuffer]\nmain=MiSTer\n[DVD-Player]\nvga_mode=rgb\n"), 0600)
	vga, ntsc, err := ycSettings(ini, "MiSTerVisionFramebuffer")
	if err != nil || vga != 2 || ntsc != 0 {
		t.Fatalf("settings = %d %d %v", vga, ntsc, err)
	}
	if vgaModeInt(map[string]string{"ypbpr": "1"}) != 1 || vgaModeInt(map[string]string{"vga_mode": "cvbs"}) != 3 {
		t.Fatal("vga_mode mapping")
	}
}

func TestProgramYCAfterHandoff(t *testing.T) {
	for _, tc := range []struct {
		mode               string
		send               bool
		config, subcarrier uint16
	}{
		{mode: "rgb"},
		{mode: "ypbpr"},
		{mode: "svideo", send: true, config: 1},
		{mode: "cvbs", send: true, config: 3},
		{mode: "subcarrier", send: true, subcarrier: 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "MiSTer.ini")
			if err := os.WriteFile(path, []byte("[MiSTer]\nvga_mode="+tc.mode+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var reads, writes int
			sendErr := errors.New("ack timeout")
			_, attempted, err := programYCFromINI(context.Background(), path, framebufferCore, func() (videoInfo, error) {
				reads++
				if reads == 1 {
					return videoInfo{}, nil
				}
				return ss1Menu, nil
			}, func(p ycParams) error {
				writes++
				words := p.words()
				if words[0] != tc.config || words[6] != tc.subcarrier {
					t.Fatalf("FPGA config = %#x, subcarrier = %d", words[0], words[6])
				}
				if p.PhaseInc != 157428344209 {
					t.Fatalf("unexpected phase %d", p.PhaseInc)
				}
				return sendErr
			})
			if tc.send {
				if !attempted || !errors.Is(err, sendErr) || reads != 2 || writes != 1 {
					t.Fatalf("attempted=%t error=%v reads=%d writes=%d", attempted, err, reads, writes)
				}
			} else if attempted || err != nil || reads != 0 || writes != 0 {
				t.Fatal("unexpected encoder access", attempted, err, reads, writes)
			}
		})
	}
}
