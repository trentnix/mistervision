package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	updateapi "mistervision/internal/update"
)

// entry records whether rollback restores an original or removes a new file.
// Backup and staged filenames are numeric, never supplied by archive paths.
type entry struct {
	Name         string
	HadOriginal  bool
	OriginalMode uint32
	OriginalSize int64
	SHA256       string
}

func (e entry) required() bool {
	return e.Name == "mistervision/mistervision" || e.Name == "mistervision/mplayer-arm"
}

func (i *Installer) lock() (func(), error) {
	if !filepath.IsAbs(i.root) || !filepath.IsAbs(i.launcher) {
		return nil, errors.New("update destinations must be absolute")
	}
	actual, err := filepath.EvalSymlinks(i.root)
	if err != nil || actual != i.root {
		return nil, errors.New("update directory is missing or uses symlinks")
	}
	fd, err := syscall.Open(filepath.Join(i.root, ".update.lock"), syscall.O_RDWR|syscall.O_CREAT|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "update lock")
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("update lock is not a regular file")
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, errors.New("another update is active")
	}
	return func() { _ = syscall.Flock(fd, syscall.LOCK_UN); file.Close() }, nil
}

func (i *Installer) backup(ctx context.Context, stage string, entries []entry) error {
	var size int64
	for index := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		dest := i.destination(entries[index].Name)
		if err := safeParent(filepath.Dir(dest)); err != nil {
			return err
		}
		info, err := os.Lstat(dest)
		if errors.Is(err, os.ErrNotExist) {
			if entries[index].required() {
				return errors.New("installed player pair is incomplete")
			}
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("installed update target is not a regular file")
		}
		size += info.Size()
		if info.Size() > 64<<20 || size > maxExpanded {
			return errors.New("installed files exceed rollback limits")
		}
		hash := sha256.New()
		n, err := copyFile(filepath.Join(stage, fmt.Sprintf("old-%d", index)), dest, 0600, hash, false)
		if err != nil {
			return err
		}
		if n != info.Size() || (n == 0 && entries[index].required()) {
			return errors.New("incomplete update backup")
		}
		entries[index].HadOriginal = true
		entries[index].OriginalMode = uint32(info.Mode().Perm())
		entries[index].OriginalSize = n
		entries[index].SHA256 = hex.EncodeToString(hash.Sum(nil))
	}
	return nil
}

func writeJournal(stage string, entries []entry) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if len(data) > 64<<10 {
		return errors.New("update journal exceeds recovery limit")
	}
	if err := durableWrite(filepath.Join(stage, "journal.json"), data, 0600); err != nil {
		return err
	}
	return syncDir(stage)
}

// checkReplacementSpace runs before publishing the journal. Each replacement
// needs space for an atomic copy in addition to growth from earlier files.
// The running executable can hold its old blocks until the client restarts.
func checkReplacementSpace(stage string, entries []entry) error {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(stage, &fs); err != nil {
		return err
	}
	block := int64(fs.Bsize)
	blocks := func(size int64) int64 { return (size + block - 1) / block }
	var scratch, growth int64
	for index, entry := range entries {
		next, err := os.Stat(filepath.Join(stage, fmt.Sprintf("new-%d", index)))
		if err != nil {
			return err
		}
		newBlocks := blocks(next.Size())
		var oldBlocks int64
		if entry.HadOriginal {
			oldBlocks = blocks(entry.OriginalSize)
		}
		scratch = max(scratch, oldBlocks, newBlocks)
		if entry.Name == "mistervision/mistervision" {
			oldBlocks = 0
		}
		growth += max(0, newBlocks-oldBlocks)
	}
	if uint64(scratch+growth+1) > fs.Bavail { // Include the commit marker.
		return syscall.ENOSPC
	}
	return nil
}

func (i *Installer) recover() (bool, error) {
	i.cleanRetired()
	pending := filepath.Join(i.root, pendingName)
	info, err := os.Lstat(pending)
	if errors.Is(err, os.ErrNotExist) {
		i.removeStages()
		return false, nil
	}
	if err != nil {
		return false, errors.Join(updateapi.ErrRecovery, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, updateapi.ErrManualRecovery
	}
	committed, err := readRecord(filepath.Join(pending, "committed"), 16)
	if err == nil && string(committed) == "1\n" {
		_ = i.retirePending()
		i.removeStages()
		return false, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, errors.Join(updateapi.ErrRecovery, err)
	}
	data, err := readRecord(filepath.Join(pending, "journal.json"), 64<<10)
	var entries []entry
	if err != nil {
		return false, recoveryReadError(err)
	}
	if json.Unmarshal(data, &entries) != nil || len(entries) == 0 || len(entries) > maxFiles {
		return false, updateapi.ErrManualRecovery
	}
	seen := make(map[string]bool)
	// Validate every entry and backup before changing any destination.
	for index, entry := range entries {
		if !allowed(entry.Name) || entry.Name == "SHA256SUMS" || seen[entry.Name] || entry.OriginalMode > 0777 {
			return false, updateapi.ErrManualRecovery
		}
		seen[entry.Name] = true
		if !entry.HadOriginal {
			if entry.required() || entry.OriginalMode != 0 || entry.OriginalSize != 0 || entry.SHA256 != "" {
				return false, updateapi.ErrManualRecovery
			}
			continue
		}
		if err := entry.verifyOriginal(filepath.Join(pending, fmt.Sprintf("old-%d", index)), false); err != nil {
			return false, recoveryReadError(err)
		}
	}
	if !seen["mistervision/mistervision"] || !seen["mistervision/mplayer-arm"] {
		return false, updateapi.ErrManualRecovery
	}
	// A rollback never uses the incoming bundle. Reclaim its space first,
	// including downloads left by earlier installer versions.
	_ = os.Remove(filepath.Join(pending, "archive.zip"))
	if err := os.Remove(filepath.Join(pending, replacementName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, errors.Join(updateapi.ErrRecovery, err)
	}
	for index := range entries {
		_ = os.Remove(filepath.Join(pending, fmt.Sprintf("new-%d", index)))
	}
	for index, entry := range entries {
		dest := i.destination(entry.Name)
		if entry.HadOriginal {
			backup := filepath.Join(pending, fmt.Sprintf("old-%d", index))
			if entry.verifyOriginal(dest, true) == nil {
				continue
			}
			err = replaceWithMode(dest, backup, os.FileMode(entry.OriginalMode), true)
		} else {
			err = safeParent(filepath.Dir(dest))
			if err == nil {
				err = os.Remove(dest)
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
				if err == nil {
					err = syncDir(filepath.Dir(dest))
				}
			}
		}
		if err != nil {
			return false, errors.Join(updateapi.ErrRecovery, err)
		}
	}
	if err := i.retirePending(); err != nil {
		return true, errors.Join(updateapi.ErrRecovery, err)
	}
	i.removeStages()
	return true, nil
}

// Missing or invalid rollback files require manual recovery. Keep I/O errors
// distinct so startup can retry after a storage problem has been fixed.
func recoveryReadError(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, updateapi.ErrManualRecovery) {
		return updateapi.ErrManualRecovery
	}
	return errors.Join(updateapi.ErrRecovery, err)
}

// verifyOriginal checks content against the journal. Installed files must also
// match the original mode. Backups use private permissions.
func (e entry) verifyOriginal(path string, installed bool) error {
	if e.SHA256 == "" || e.OriginalSize < 0 || e.OriginalSize > 64<<20 || (e.required() && e.OriginalSize == 0) {
		return updateapi.ErrManualRecovery
	}
	if installed {
		if err := safeParent(filepath.Dir(path)); err != nil {
			return err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != e.OriginalSize || (installed && uint32(info.Mode().Perm()) != e.OriginalMode) {
		return updateapi.ErrManualRecovery
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, e.OriginalSize+1))
	if err != nil {
		return err
	}
	if n != e.OriginalSize || hex.EncodeToString(hash.Sum(nil)) != e.SHA256 {
		return updateapi.ErrManualRecovery
	}
	return nil
}

// retirePending removes a finished transaction from the recovery path before
// deleting its files. A reboot during deletion can only leave retired files.
func (i *Installer) retirePending() error {
	retired := filepath.Join(i.root, retiredName)
	if err := os.Rename(filepath.Join(i.root, pendingName), retired); err != nil {
		return err
	}
	if err := syncDir(i.root); err != nil {
		return err
	}
	_ = os.RemoveAll(retired)
	return nil
}

// cleanRetired retries deletion, including a prior failure to sync the rename.
func (i *Installer) cleanRetired() {
	retired := filepath.Join(i.root, retiredName)
	if _, err := os.Lstat(retired); err == nil && syncDir(i.root) == nil {
		_ = os.RemoveAll(retired)
	}
}

// removeStages discards downloads left by a process that stopped before the
// journal was published. No installed file has changed at that stage.
func (i *Installer) removeStages() {
	entries, _ := os.ReadDir(i.root)
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".update-stage-") {
			_ = os.RemoveAll(filepath.Join(i.root, entry.Name()))
		}
	}
}

// safeParent rejects symlinked directory components before creating missing
// notice directories. Archive paths have already passed the fixed allowlist.
func safeParent(dir string) error {
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := safeParent(parent); err != nil {
			return err
		}
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return os.Mkdir(dir, 0755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("update destination uses a non-directory or symlink")
	}
	return nil
}

func syncDir(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}

func durableWrite(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}

func copyFile(dest, source string, mode os.FileMode, digest io.Writer, restoreMode bool) (int64, error) {
	src, err := os.Open(source)
	if err != nil {
		return 0, err
	}
	defer src.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return 0, err
	}
	var writer io.Writer = out
	if digest != nil {
		writer = io.MultiWriter(out, digest)
	}
	size, err := io.Copy(writer, io.LimitReader(src, (64<<20)+1))
	if err == nil && size > 64<<20 {
		err = errors.New("update file exceeds size limit")
	}
	// OpenFile applies umask. Restore the recorded permissions on the private
	// copy before publishing it. FAT mounts can already supply the correct mode.
	if err == nil && restoreMode {
		var info os.FileInfo
		info, err = out.Stat()
		if err == nil && info.Mode().Perm() != mode {
			err = out.Chmod(mode)
		}
	}
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return size, err
}

const replacementName = "replacement"

// replaceFile keeps the destination present throughout replacement. Backups
// remain intact until all files and the commit marker have been synchronized.
func replaceFile(dest, source string, mode os.FileMode) error {
	return replaceWithMode(dest, source, mode, false)
}

func replaceWithMode(dest, source string, mode os.FileMode, restoreMode bool) error {
	if err := safeParent(filepath.Dir(dest)); err != nil {
		return err
	}
	if info, err := os.Lstat(dest); err == nil && !info.Mode().IsRegular() {
		return errors.New("update target is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// The installation lock allows one copy at a time. Keep it with the
	// journal so recovery can reclaim a partial copy before rollback.
	name := filepath.Join(filepath.Dir(source), replacementName)
	defer os.Remove(name)
	if _, err := copyFile(name, source, mode, nil, restoreMode); err != nil {
		return err
	}
	if err := os.Rename(name, dest); err != nil {
		return err
	}
	return syncDir(filepath.Dir(dest))
}

// readRecord bounds recovery metadata and refuses non-regular files.
func readRecord(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, updateapi.ErrManualRecovery
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = updateapi.ErrManualRecovery
	}
	return data, err
}
