// Package atomicfile replaces a file in one step.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// WriteFileIn replaces path like WriteFile and creates missing parent
// directories with dirPerm.
func WriteFileIn(path string, data []byte, dirPerm, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	return WriteFile(path, data, perm)
}

// WriteFileInKeepMode replaces path like WriteFileIn, but keeps the permission
// bits of an existing target. A new target gets perm.
func WriteFileInKeepMode(path string, data []byte, dirPerm, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	return WriteFileKeepMode(path, data, perm)
}

// WriteFileKeepMode replaces path like WriteFile, but keeps the permission bits
// of an existing target. A new target gets perm.
func WriteFileKeepMode(path string, data []byte, perm fs.FileMode) error {
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	return WriteFile(path, data, perm)
}

// WriteFile replaces path with data. It writes a unique temporary file in the
// target directory, syncs it, gives it perm, and renames it over path. It then
// syncs the directory where the platform supports it. A reader sees the old
// file or the new one, never a mix, and a power loss leaves one of them rather
// than an empty file. Two writers cannot interleave. The caller creates the
// directory; the name starts with a dot, so a temporary file does not show up
// as content.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return syncDir(dir)
}

// syncDir flushes a directory entry change to disk. Windows does not support
// syncing a directory handle, so the error there is ignored.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if runtime.GOOS == "windows" {
		return closeErr
	}
	if syncErr != nil && !errors.Is(syncErr, syscall.EINVAL) && !errors.Is(syncErr, syscall.ENOTSUP) {
		return syncErr
	}
	return closeErr
}
