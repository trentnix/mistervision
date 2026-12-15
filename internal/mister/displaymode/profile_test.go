package displaymode

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestINIProfileIndex(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record []byte
		want   int
		fail   bool
	}{
		{"unset", []byte{0, 0, 0, 255}, 0, false},
		{"main", []byte{0x34, 0x99, 0xba, 0}, 0, false},
		{"first", []byte{0x34, 0x99, 0xba, 1}, 1, false},
		{"third", []byte{0x34, 0x99, 0xba, 3}, 3, false},
		{"first folder slot", []byte{0x34, 0x99, 0xba, 4}, 4, false},
		{"last folder slot", []byte{0x34, 0x99, 0xba, 64}, 64, false},
		{"invalid", []byte{0x34, 0x99, 0xba, 65}, 0, true},
		{"short", []byte{0x34}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := iniProfileIndex(tc.record)
			if got != tc.want || (err != nil) != tc.fail {
				t.Fatalf("got %d, %v", got, err)
			}
		})
	}
}

func TestINIProfilePath(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"MiSTer.ini", "MiSTer_z.ini", "MiSTer_A.ini", "MiSTer_b.INI", "unrelated.ini"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("[MiSTer]\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Root slots must still resolve if the INI folder exists.
	if err := os.Mkdir(filepath.Join(root, "INI"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "INI", "A.ini"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, consoleMode := range []bool{false, true} {
		for i, name := range []string{"MiSTer.ini", "MiSTer_A.ini", "MiSTer_b.INI", "MiSTer_z.ini"} {
			got, err := iniProfilePath(root, i, consoleMode)
			if err != nil || got != filepath.Join(root, name) {
				t.Fatalf("slot %d with ConsoleMode %t: %q, %v", i, consoleMode, got, err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, "MiSTer_extra.ini"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := iniProfilePath(root, 1, false); err == nil {
		t.Fatal("accepted ambiguous alternate layout")
	}
	if _, err := iniProfilePath(root, 0, false); err != nil {
		t.Fatalf("Main should not depend on alternate layout: %v", err)
	}
}

func TestINIProfileRejectsMissingAndUnsafeFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		file  string
		index int
		kind  string
	}{
		{"missing", "", 1, ""}, {"invalid-index", "", 65, ""},
		{"missing-folder", "", 4, ""}, {"folder-as-file", "INI", 4, "file"},
		{"symlinked-folder", "INI", 4, "linked-folder"},
		{"directory", "MiSTer_a.ini", 1, "directory"},
		{"symlink", "MiSTer_a.ini", 1, "symlink"},
		{"long-name", "MiSTer_" + strings.Repeat("a", 60) + ".ini", 1, "file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, tc.file)
			var err error
			switch tc.kind {
			case "directory":
				err = os.Mkdir(path, 0700)
			case "symlink":
				err = os.Symlink("/missing", path)
			case "linked-folder":
				target := t.TempDir()
				if err = os.WriteFile(filepath.Join(target, "profile.ini"), nil, 0600); err == nil {
					err = os.Symlink(target, path)
				}
			case "file":
				err = os.WriteFile(path, nil, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := iniProfilePath(root, tc.index, false); err == nil {
				t.Fatal("accepted unsafe profile")
			}
		})
	}
}

func TestFolderINIProfilesKeepTheirHostSlots(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "INI")
	if err := os.MkdirAll(filepath.Join(folder, "A-directory.ini"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Z Arcade.ini", "hdmi.INI", ".A-hidden.ini", "A.txt", strings.Repeat("A", 120) + ".ini"} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		slot int
		name string
	}{{4, "hdmi.INI"}, {5, "Z Arcade.ini"}} {
		got, err := iniProfilePath(root, tc.slot, false)
		if err != nil || got != filepath.Join(folder, tc.name) {
			t.Fatalf("slot %d: %q, %v", tc.slot, got, err)
		}
	}
	if _, err := iniProfilePath(root, 1, false); err == nil {
		t.Fatal("empty root slot fell through to the INI folder")
	}
	if _, err := iniProfilePath(root, 6, false); err == nil {
		t.Fatal("missing INI folder slot was accepted")
	}
	if _, err := iniProfilePath(root, 4, true); err == nil || !strings.Contains(err.Error(), "ConsoleMode") {
		t.Fatalf("folder profile reached ConsoleMode handoff: %v", err)
	}
}

func TestFolderINIProfilesStopAtHostLimit(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "INI")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 62; i >= 1; i-- {
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("profile%02d.ini", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := iniProfilePath(root, 64, false)
	if err != nil || got != filepath.Join(folder, "profile61.ini") {
		t.Fatalf("last slot: %q, %v", got, err)
	}
}

func TestFolderINILookupUsesSDRootStorage(t *testing.T) {
	for _, tc := range []struct {
		name, wantError string
		setting         []byte
	}{
		{name: "default SD card"},
		{name: "explicit SD card", setting: []byte{0, 0, 0, 0}},
		{name: "USB root", setting: []byte{1, 0, 0, 0}, wantError: "require SD card storage"},
		{name: "corrupt root selection", setting: []byte{0}, wantError: "invalid MiSTer root storage setting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			config := filepath.Join(root, "config")
			folder := filepath.Join(root, "INI")
			for _, dir := range []string{config, folder} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.setting != nil {
				if err := os.WriteFile(filepath.Join(config, "device.bin"), tc.setting, 0600); err != nil {
					t.Fatal(err)
				}
			}
			profile := filepath.Join(folder, "TV.ini")
			rootProfile := filepath.Join(root, "MiSTer_TV.ini")
			for _, filename := range []string{profile, rootProfile} {
				if err := os.WriteFile(filename, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := iniProfilePath(root, 1, false); err != nil || got != rootProfile {
				t.Fatalf("root alternate resolution changed: %q, %v", got, err)
			}
			got, err := iniProfilePath(root, 4, false)
			if tc.wantError == "" {
				if err != nil || got != profile {
					t.Fatalf("SD folder profile: %q, %v", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) || got != "" {
				t.Fatalf("uncertain root returned a profile: %q, %v", got, err)
			}
		})
	}
}

func TestFolderINIOrderingRejectsAmbiguousOrUnsafeFiles(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "INI")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/missing", filepath.Join(folder, "arcade.ini")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "TV.ini"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := iniProfilePath(root, 4, false); err == nil {
		t.Fatal("selected symlink was accepted")
	}
	got, err := iniProfilePath(root, 5, false)
	if err != nil || got != filepath.Join(folder, "TV.ini") {
		t.Fatalf("unselected symlink shifted the host list: %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(folder, "tv.INI"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := iniProfilePath(root, 5, false); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("case-equivalent names accepted: %v", err)
	}
	// A tie among other profiles leaves a uniquely named selection usable.
	last := filepath.Join(folder, "Z.ini")
	if err := os.WriteFile(last, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := iniProfilePath(root, 7, false); err != nil || got != last {
		t.Fatalf("unambiguous later profile: %q, %v", got, err)
	}
}

func TestConfigureINIOnlyChangesSelectedProfile(t *testing.T) {
	for _, tc := range []struct {
		name      string
		transform func([]byte) ([]byte, error)
	}{
		{"consolemode", func(data []byte) ([]byte, error) { return consoleModeConfig(data, false) }}, {"interlaced", CoreConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			backup := t.TempDir()
			main := filepath.Join(root, "MiSTer.ini")
			alternate := filepath.Join(root, "MiSTer_TV.ini")
			original := []byte("[MiSTer]\nvga_mode=rgb\n[Menu]\nvga_scaler=1\n")
			for _, path := range []string{main, alternate} {
				if err := os.WriteFile(path, original, 0600); err != nil {
					t.Fatal(err)
				}
			}
			selected, err := iniProfilePath(root, 1, false)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := configureINI(selected, backup, tc.name, tc.transform); err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range []string{main, filepath.Join(backup, "MiSTer_TV.ini.before-"+tc.name)} {
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, original) {
					t.Fatalf("original changed at %s: %v", path, err)
				}
			}
			got, err := os.ReadFile(alternate)
			if err != nil {
				t.Fatal(err)
			}
			want, err := tc.transform(original)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatal("selected profile differs from managed transform")
			}
			// A later edit must not replace the first backup.
			changed := append([]byte("; later edit\n"), original...)
			if err := os.WriteFile(alternate, changed, 0600); err != nil {
				t.Fatal(err)
			}
			if err := configureINI(selected, backup, tc.name, tc.transform); err != nil {
				t.Fatal(err)
			}
			got, err = os.ReadFile(filepath.Join(backup, "MiSTer_TV.ini.before-"+tc.name))
			if err != nil || !bytes.Equal(got, original) {
				t.Fatal("backup was replaced")
			}
		})
	}
}

func TestConfigureINISeparatesRootAndFolderBackups(t *testing.T) {
	root, backup := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "INI"), 0700); err != nil {
		t.Fatal(err)
	}
	const name = "MiSTer_TV.ini"
	originalRoot := []byte("[MiSTer]\nvga_mode=rgb\n")
	originalFolder := []byte("[MiSTer]\nvga_mode=ypbpr\n")
	rootPath, folderPath := filepath.Join(root, name), filepath.Join(root, "INI", name)
	for path, data := range map[string][]byte{rootPath: originalRoot, folderPath: originalFolder} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, slot := range []int{1, 4, 4} {
		selected, err := iniProfilePath(root, slot, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := configureINI(selected, backup, "interlaced", CoreConfig); err != nil {
			t.Fatal(err)
		}
	}
	for filename, original := range map[string][]byte{name: originalRoot, "INI-" + name: originalFolder} {
		data, err := os.ReadFile(filepath.Join(backup, filename+".before-interlaced"))
		if err != nil || !bytes.Equal(data, original) {
			t.Fatalf("incorrect backup for %s: %q, %v", filename, data, err)
		}
	}
}

func TestConfigureINIBackupFailureLeavesProfileUnchanged(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MiSTer.ini")
	original := []byte("[MiSTer]\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := configureINI(path, filepath.Join(root, "missing"), "consolemode", func(data []byte) ([]byte, error) { return consoleModeConfig(data, false) }); err == nil {
		t.Fatal("missing backup directory accepted")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("profile changed after failed backup")
	}
}

func TestConfigureINIRejectsInvalidBackup(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MiSTer.ini")
	original := []byte("[MiSTer]\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".before-consolemode", 0700); err != nil {
		t.Fatal(err)
	}
	if err := configureINI(path, root, "consolemode", func(data []byte) ([]byte, error) { return consoleModeConfig(data, false) }); err == nil {
		t.Fatal("accepted a directory as backup")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("profile changed without a valid backup")
	}
}

func TestININameKeyPreservesNonASCII(t *testing.T) {
	if got := iniNameKey("MiSTer_É.ini"); got != "mister_É.ini" {
		t.Fatalf("host filename ordering changed: %q", got)
	}
}

func TestConfigureINIIgnoresInterruptedTemporaryBackup(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "MiSTer.ini")
	original := []byte("[MiSTer]\nvga_mode=rgb\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	// Simulate a process killed while writing its unpublished temporary backup.
	if err := os.WriteFile(filepath.Join(root, ".mistervision-interrupted"), original[:4], 0600); err != nil {
		t.Fatal(err)
	}
	if err := configureINI(path, root, "consolemode", func(data []byte) ([]byte, error) { return consoleModeConfig(data, false) }); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path + ".before-consolemode")
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("backup incomplete: %q, %v", got, err)
	}
	configured, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(configured, []byte(consoleModeBlockStart)) {
		t.Fatal("configuration not published")
	}
}

func TestReplaceFailureRemovesUnpublishedFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "destination")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := replace(target, []byte("new contents")); err == nil {
		t.Fatal("replaced a directory")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "destination" || !entries[0].IsDir() {
		t.Fatal("failed publication changed destination or leaked a temporary file")
	}
}
