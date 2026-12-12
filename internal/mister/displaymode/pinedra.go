package displaymode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// PinedraEnv marks the client started under the Pinedra GPU core.
const PinedraEnv = "MISTERVISION_PINEDRA"

// pinedraCore is the MGL name the core loads under. MiSTer.ini sections and
// the core's OSD settings use it; Pinedra Collection's daemon ignores it.
const pinedraCore = "MiSTerVisionGPU"

// PinedraFiles names the core and driver that must travel together, relative
// to the settings directory: a copy of Pinedra's core and its lib/ directory.
func PinedraFiles(directory string) (core, lib string) {
	return filepath.Join(directory, "pinedra", pinedraCore+".rbf"), filepath.Join(directory, "pinedra", "lib")
}

// RunPinedra loads the Pinedra GPU core and starts a client that draws through
// it. The menu returns after the client exits, as with the interlaced core.
func RunPinedra(ctx context.Context, directory string, args []string) (err error) {
	directory, err = filepath.Abs(directory)
	if err != nil {
		return err
	}
	core, lib := PinedraFiles(directory)
	for _, file := range []string{core, filepath.Join(lib, "libSDL2-2.0.so.0"), filepath.Join(lib, "libGL.so.1")} {
		if info, statErr := os.Stat(file); statErr != nil || info.Size() == 0 {
			return fmt.Errorf("Pinedra renderer requires %s (copy Pinedra GPU's core and lib/ there)", file)
		}
	}
	if !strings.HasPrefix(directory, "/media/fat/") || strings.ContainsAny(directory, "<>&\r\n") {
		return errors.New("Pinedra renderer files must be on the SD card")
	}
	lock, err := os.OpenFile("/tmp/mistervision-display.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another client owns the display")
	}
	active, err := os.ReadFile("/tmp/CORENAME")
	if err != nil || strings.TrimSpace(string(active)) != "MENU" {
		return errors.New("start the Pinedra renderer from the normal MiSTer menu")
	}
	mgl := filepath.Join(directory, "pinedra", pinedraCore+".mgl")
	rbf := strings.TrimSuffix(strings.TrimPrefix(core, "/media/fat/"), ".rbf")
	if err = replace(mgl, []byte("<mistergamedescription><rbf>"+rbf+"</rbf><setname same_dir=\"1\">"+pinedraCore+"</setname></mistergamedescription>\n")); err != nil {
		return err
	}
	owner := strconv.Itoa(os.Getpid())
	defer func() {
		err = errors.Join(err, stopOrphans(owner))
		if err == nil && os.Getenv(LauncherEnv) == "1" {
			return
		}
		restore, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err = errors.Join(err, command(restore, "load_core /media/fat/menu.rbf"))
		err = errors.Join(err, waitCore(restore, "MENU", false))
	}()
	if err = command(ctx, "load_core "+mgl); err != nil {
		return err
	}
	ready, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err = waitCore(ready, pinedraCore, false); err != nil {
		return err
	}
	return runChild(ctx, args, PinedraEnv+"=1", ownerEnv+"="+owner, NativeAnalogEnv+"=0", "PND_STICK_DPAD=1",
		"LD_LIBRARY_PATH="+lib, "PND_GONE_NOTE=/tmp/mistervision-pinedra-gone")
}
