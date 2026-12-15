package displaymode

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	rootINIAlternates = 3
	maxINIAlternates  = 64
	iniFolder         = "INI"
)

// ActiveINIPath resolves the host's selected INI profile without changing it.
// Failure is explicit: editing Main when another profile is active is unsafe.
func ActiveINIPath() (string, error) {
	return activeINIPath(false)
}

func activeINIPath(consoleMode bool) (string, error) {
	index, err := activeINIIndex()
	if err != nil {
		return "", fmt.Errorf("cannot determine active MiSTer INI profile: %w", err)
	}
	if index > rootINIAlternates && !consoleMode {
		if err := requireStandardINIHost("/proc"); err != nil {
			return "", err
		}
	}
	return iniProfilePath("/media/fat", index, consoleMode)
}

// requireStandardINIHost checks the running host because a replacement can
// inherit a selection record it does not interpret as an INI folder slot.
func requireStandardINIHost(proc string) error {
	pid, err := findMainIn(proc)
	if err != nil {
		return fmt.Errorf("cannot identify MiSTer host for the INI folder profile: %w", err)
	}
	executable, err := os.Readlink(filepath.Join(proc, strconv.Itoa(pid), "exe"))
	if err != nil {
		return fmt.Errorf("cannot verify MiSTer host for the INI folder profile: %w", err)
	}
	if executable != "/media/fat/MiSTer" {
		return errors.New("INI folder profiles require the standard MiSTer host. Reload Menu with the standard host or select Main or a root alternate profile")
	}
	return nil
}

// iniProfileIndex follows Main_MiSTer's altcfg shared-memory record. An unset
// signature means Main, as it does in the host. Unknown indices fail closed.
func iniProfileIndex(record []byte) (int, error) {
	if len(record) != 4 {
		return 0, errors.New("incomplete MiSTer INI selection record")
	}
	if record[0] != 0x34 || record[1] != 0x99 || record[2] != 0xba {
		return 0, nil
	}
	if record[3] > maxINIAlternates {
		return 0, errors.New("unsupported MiSTer INI profile index")
	}
	return int(record[3]), nil
}

// iniProfilePath matches cfg_get_name. Main_MiSTer reserves slots 0–3 for
// root profiles even when some are absent, then assigns INI folder profiles.
func iniProfilePath(root string, index int, consoleMode bool) (string, error) {
	if index < 0 || index > maxINIAlternates {
		return "", errors.New("unsupported MiSTer INI profile index")
	}
	directory := root
	name := "MiSTer.ini"
	if index != 0 {
		folder := index > rootINIAlternates
		if folder {
			// Both hosts must understand the new layout for ConsoleMode to
			// switch to standard Main and restore the previous menu safely.
			if consoleMode {
				return "", errors.New("select Main or a root INI profile before launching MiSTerVision from ConsoleMode")
			}
			if err := requireSDINIStorage(root); err != nil {
				return "", err
			}
			directory = filepath.Join(root, iniFolder)
			info, err := os.Lstat(directory)
			if err != nil {
				return "", fmt.Errorf("cannot read MiSTer INI folder for the selected profile. Reload Menu: %w", err)
			}
			if !info.IsDir() {
				return "", errors.New("MiSTer INI folder must be a directory on the SD card")
			}
			index -= rootINIAlternates
		}
		var err error
		name, err = alternateININame(directory, index, folder)
		if err != nil {
			return "", err
		}
	}
	path := filepath.Join(directory, name)
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("active MiSTer INI profile: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("active MiSTer INI profile must be a regular file")
	}
	return path, nil
}

// requireSDINIStorage checks Main_MiSTer's persisted root storage selection.
// The application can resolve folder profiles only on its SD card root.
func requireSDINIStorage(root string) error {
	path := filepath.Join(root, "config", "device.bin")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil // Main defaults to the SD card without a storage setting.
	}
	if err != nil {
		return fmt.Errorf("cannot read MiSTer root storage setting: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != 4 {
		return errors.New("invalid MiSTer root storage setting")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("cannot read MiSTer root storage setting: %w", err)
	}
	if len(data) != 4 {
		return errors.New("invalid MiSTer root storage setting")
	}
	if binary.LittleEndian.Uint32(data) != 0 {
		return errors.New("INI folder profiles require SD card storage. Switch MiSTer to SD card storage and reload Menu")
	}
	return nil
}

// alternateININame sorts the names that the host can select. An unsafe entry
// still occupies its place in the list and is rejected if it is selected.
func alternateININame(directory string, index int, folder bool) (string, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		lower := iniNameKey(name)
		if !strings.HasSuffix(lower, ".ini") {
			continue
		}
		if folder {
			// The host uses a 128-byte buffer for "INI/<name>" including
			// its terminator. It skips hidden entries and subdirectories.
			if name[0] == '.' || entry.IsDir() || len(iniFolder)+1+len(name) >= 128 {
				continue
			}
		} else {
			if !strings.HasPrefix(lower, "mister_") {
				continue
			}
			if len(name) > 63 {
				return "", errors.New("alternate MiSTer INI filename exceeds host limit")
			}
		}
		names = append(names, name)
	}
	// Older hosts can choose the first three root files in directory order.
	// Keep rejecting extra root files when resolving a root alternate.
	if !folder && len(names) > rootINIAlternates {
		return "", errors.New("cannot resolve active profile with more than three alternate MiSTer INI files")
	}
	sort.Slice(names, func(i, j int) bool { return iniNameKey(names[i]) < iniNameKey(names[j]) })
	if index > len(names) {
		return "", errors.New("selected alternate MiSTer INI file is missing. Reload Menu and select a profile again")
	}
	for i := 1; i < len(names); i++ {
		// A tie elsewhere in the folder cannot change the selected slot.
		if folder && i != index-1 && i != index {
			continue
		}
		if iniNameKey(names[i-1]) == iniNameKey(names[i]) {
			return "", errors.New("ambiguous alternate MiSTer INI filenames. Reload Menu after resolving them")
		}
	}
	return names[index-1], nil
}

// iniNameKey matches the host's ASCII case folding without reordering UTF-8 names.
func iniNameKey(name string) string {
	b := []byte(name)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// configureINI preserves a per-profile original before publishing a managed
// section. Existing backups are retained, including backups from Main-only builds.
func configureINI(path, directory, purpose string, transform func([]byte) ([]byte, error)) error {
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	configured, err := transform(original)
	if err != nil {
		return err
	}
	if string(configured) == string(original) {
		return nil
	}
	name := filepath.Base(path)
	if filepath.Base(filepath.Dir(path)) == iniFolder {
		// Root profiles start with MiSTer, leaving a separate backup namespace.
		name = iniFolder + "-" + name
	}
	backup := filepath.Join(directory, name+".before-"+purpose)
	// Display supervisors hold the display lock across this check and publish.
	// Write and sync a temporary file before exposing the final backup name.
	// An interrupted temporary write cannot become the next launch's backup.
	info, err := os.Lstat(backup)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := replace(backup, original); err != nil {
			return err
		}
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return errors.New("MiSTer INI backup must be a regular file")
	}
	return replace(path, configured)
}
