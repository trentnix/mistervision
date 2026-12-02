package displaymode

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"mistervision/internal/diagnostics"
)

// restoreYC restores the analog color signal after a Menu core reload,
// while Main is stopped and before the client can access the FPGA.
func restoreYC(ctx context.Context, section string, log *diagnostics.Log) error {
	p, used, err := programYC(ctx, section)
	if err != nil {
		log.Record("mister.yc", slog.Bool("sent", false), slog.String("error_kind", diagnostics.ErrorKind(err)))
		return fmt.Errorf("configuring analog color after core load: %w", err)
	}
	if used {
		log.Record("mister.yc", slog.Bool("sent", true), slog.String("standard", p.Standard), slog.Int("config", int(p.Config)), slog.Bool("subcarrier", p.Subcarrier != 0), slog.Uint64("phase_inc", p.PhaseInc), slog.Int("burst_start", p.BurstStart), slog.Int("burst_end", p.BurstEnd), slog.Bool("override", p.Override))
	}
	return nil
}

func programYC(ctx context.Context, section string) (p ycParams, used bool, err error) {
	ini, err := ActiveINIPath()
	if err != nil {
		return p, false, err
	}
	return programYCFromINI(ctx, ini, section, readVideoInfo, sendYC)
}

func programYCFromINI(ctx context.Context, ini, section string, read func() (videoInfo, error), send func(ycParams) error) (p ycParams, used bool, err error) {
	vga, ntsc, err := ycSettings(ini, section)
	if err != nil {
		return p, false, err
	}
	if vga < 2 {
		return p, false, nil
	}
	name, _ := readObservation("/tmp/RBFNAME", 128)
	core := strings.TrimSpace(string(name))
	overrides := readYCOverrides("/media/fat/yc.txt", core)
	// The FPGA measures a new core's video within a few frames.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := ctx.Err(); err != nil {
			return p, false, err
		}
		v, readErr := read()
		if readErr != nil {
			return p, false, readErr
		}
		p, err = computeYC(v, vga, ntsc, core, overrides)
		if err == nil {
			return p, true, send(p)
		}
		if time.Now().After(deadline) {
			return p, false, err
		}
		if e := delay(ctx); e != nil {
			return p, false, e
		}
	}
}
