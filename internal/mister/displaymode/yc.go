package displaymode

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// Main programs the S-Video/composite encoder (UIO_SET_YC_PAR) only when its
// periodic video poll first detects a core's video. After a core load,
// MiSTerVision pauses Main before that poll has reliably happened, which
// leaves the encoder off and native Y/C output monochrome. With Main paused,
// MiSTerVision owns the FPGA bus, so it sends the same parameters itself.
// The calculation follows Main_MiSTer release 20261010 video.cpp set_yc_mode.

// videoInfo holds the UIO_GET_VRES fields set_yc_mode uses.
type videoInfo struct {
	res         uint16
	width       uint32
	vtime       uint32
	ptime       uint32
	ctime       uint32
	frameClocks uint32
}

func (v videoInfo) interlaced() bool { return v.res&0x100 != 0 }

// parseVideoInfo decodes the 20 words that follow the UIO_GET_VRES command,
// in the order Main's get_video_info reads them.
func parseVideoInfo(w [20]uint16) videoInfo {
	pair := func(i int) uint32 { return uint32(w[i]) | uint32(w[i+1])<<16 }
	return videoInfo{
		res:         w[0],
		width:       pair(1),
		vtime:       pair(7),
		ptime:       pair(9),
		ctime:       pair(13),
		frameClocks: uint32(w[18]) | uint32(w[19]&0xFF)<<16,
	}
}

// ycParams is what Main sends with UIO_SET_YC_PAR.
type ycParams struct {
	Key, KeyExpand string
	Standard       string
	Config         uint16
	PhaseInc       uint64
	BurstStart     int
	BurstEnd       int
	Subcarrier     uint16
	Override       bool
}

// words returns the UIO_SET_YC_PAR payload after the command word.
func (p ycParams) words() []uint16 {
	burst := uint32(p.BurstStart)<<10 | uint32(p.BurstEnd)
	return []uint16{
		p.Config,
		uint16(p.PhaseInc), uint16(p.PhaseInc >> 16), uint16(p.PhaseInc >> 32),
		uint16(burst), uint16(burst >> 16),
		p.Subcarrier,
	}
}

// vgaModeInt mirrors Main's cfg.vga_mode_int (legacy ypbpr=1 included).
func vgaModeInt(values map[string]string) int {
	switch values["vga_mode"] {
	case "rgb":
		return 0
	case "ypbpr":
		return 1
	case "svideo":
		return 2
	case "cvbs":
		return 3
	case "subcarrier":
		return 4
	}
	if values["ypbpr"] == "1" {
		return 1
	}
	return 0
}

func divRound(n, d uint64) uint64 { return (n + d/2) / d }

// computeYC ports set_yc_mode. coreName is the RBF's own name (Main's
// user_io_get_core_name(1)); overrides holds yc.txt entries for that core.
func computeYC(v videoInfo, vgaMode, ntscMode int, coreName string, overrides []ycOverride) (ycParams, error) {
	if vgaMode < 2 {
		return ycParams{}, errors.New("vga_mode does not use the Y/C encoder")
	}
	if v.vtime == 0 || v.ptime == 0 || v.width == 0 || (v.frameClocks == 0 && v.ctime == 0) || v.res&0xFF == 0 {
		return ycParams{}, errors.New("core video has not been measured yet")
	}
	fps := float32(100000000) / float32(v.vtime)
	pal := fps < 55
	var ref float64 // Main's float literals, widened to double
	if pal || ntscMode == 1 {
		ref = float64(float32(4.43361875))
	} else if ntscMode == 2 {
		ref = float64(float32(3.575611))
	} else {
		ref = float64(float32(3.579545))
	}
	prate := float32(v.width) * 100
	prate /= float32(v.ptime)

	var phase uint64
	var clk float64
	if v.frameClocks != 0 {
		ticks := uint64(v.vtime)
		if v.interlaced() {
			ticks *= 2
		}
		clk = float64(v.frameClocks) * 100.0 / float64(ticks)
		num, den := uint64(315000000), uint64(88)
		if pal || ntscMode == 1 {
			num, den = 17734475, 4
		} else if ntscMode == 2 {
			num, den = 3575611, 1
		}
		if !v.interlaced() && !pal && ntscMode == 0 && math.Abs(clk/ref-12.0) < 0.001 {
			phase = divRound(1<<40, 12)
		} else {
			cycles := divRound(num*ticks, den*100000000)
			phase = divRound((cycles%uint64(v.frameClocks))*(1<<40), uint64(v.frameClocks)) & 0xFFFFFFFFFF
		}
	} else {
		clk = float64(float32(v.ctime) * 100 / float32(v.ptime))
		phase = uint64(int64(ref/clk*1099511627776)) & 0xFFFFFFFFFF
	}
	// Main: (int)(3.7f * (CLK_VIDEO / CLK_REF)), evaluated in double.
	start := int(float64(float32(3.7)) * (clk / ref))
	end := int(9.0*(clk/ref)) + start

	suffix := ""
	if !pal && ntscMode == 1 {
		suffix = "s"
	} else if !pal && ntscMode != 0 {
		suffix = "m"
	}
	interlace := ""
	if v.interlaced() {
		interlace = "i"
	}
	p := ycParams{BurstStart: start, BurstEnd: end}
	p.Key = fmt.Sprintf("%s_%.1f%s%s", coreName, fps, interlace, suffix)
	p.KeyExpand = fmt.Sprintf("%s_%.2f", p.Key, prate)
	for _, o := range overrides {
		if strings.EqualFold(o.key, p.Key) || strings.EqualFold(o.key, p.KeyExpand) {
			phase, p.Override = uint64(o.phase), true
			break
		}
	}
	p.PhaseInc = phase
	switch {
	case pal:
		p.Standard = "PAL"
	case ntscMode == 1:
		p.Standard = "PAL60"
	case ntscMode == 2:
		p.Standard = "PAL-M"
	default:
		p.Standard = "NTSC"
	}
	if pal || ntscMode != 0 {
		p.Config = 4
	}
	if vgaMode == 4 {
		p.Subcarrier = 1
	} else if vgaMode == 3 {
		p.Config |= 3
	} else {
		p.Config |= 1
	}
	return p, nil
}

type ycOverride struct {
	key   string
	phase int64
}

// readYCOverrides reads "<core>_..." entries from yc.txt in file order, as
// Main's yc_parse does; Main uses the first matching entry.
func readYCOverrides(path, coreName string) []ycOverride {
	var values []ycOverride
	f, err := os.Open(path)
	if err != nil {
		return values
	}
	defer f.Close()
	if coreName == "" {
		return nil
	}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if len(line) < len(coreName) || !strings.EqualFold(line[:len(coreName)], coreName) {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
			values = append(values, ycOverride{strings.TrimSpace(key), n})
		}
	}
	return values
}

// ycSettings resolves the effective vga_mode and ntsc_mode for an MGL core.
func ycSettings(iniPath, section string) (int, int, error) {
	data, err := os.ReadFile(iniPath)
	if err != nil {
		return 0, 0, err
	}
	values := menuSettings(data, section)
	ntsc, _ := strconv.Atoi(values["ntsc_mode"])
	return vgaModeInt(values), ntsc, nil
}
