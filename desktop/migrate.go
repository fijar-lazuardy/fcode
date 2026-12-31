package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const migrationMarker = ".migrating"

// legacyConfigItems are copied in this order, with credentials last.
var legacyConfigItems = []string{
	"settings.json",
	"window-state.json",
	"drafts",
	"credentials.json",
}

func legacyAppName(appName string) (string, bool) {
	if rest, ok := strings.CutPrefix(appName, "lokal"); ok && (rest == "" || rest == " Dev") {
		return "fcode" + rest, true
	}
	return "", false
}

// migrateLegacyConfig copies credentials, settings, window state and drafts
// from the old fcode config directory into the new lokal directory before
// MyGo creates or reads PathUserData. It never modifies the old directory and
// never overwrites existing lokal config files.
func migrateLegacyConfig(appDataDir, appName string) (bool, error) {
	oldName, ok := legacyAppName(appName)
	if !ok {
		return false, nil
	}
	oldDir := filepath.Join(appDataDir, oldName)
	oldInfo, err := os.Stat(oldDir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !oldInfo.IsDir() {
		return false, nil
	}

	var present []string
	for _, item := range legacyConfigItems {
		if _, err := os.Lstat(filepath.Join(oldDir, item)); err == nil {
			present = append(present, item)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	if len(present) == 0 {
		return false, nil
	}

	newDir := filepath.Join(appDataDir, appName)
	newInfo, err := os.Stat(newDir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, migrateIntoNewDir(appDataDir, oldDir, newDir, appName, present)
	}
	if err != nil {
		return false, err
	}
	if !newInfo.IsDir() {
		return false, fmt.Errorf("config path %s is not a directory", newDir)
	}

	// If newDir already has any config item and no migration marker, assume
	// the user already has a lokal config and leave it untouched.
	resuming, err := fileExists(filepath.Join(newDir, migrationMarker))
	if err != nil {
		return false, err
	}
	if !resuming {
		for _, item := range legacyConfigItems {
			exists, err := fileExists(filepath.Join(newDir, item))
			if err != nil {
				return false, err
			}
			if exists {
				return false, nil
			}
		}
	}

	return true, migrateIntoExistingDir(oldDir, newDir, present)
}

func migrateIntoNewDir(appDataDir, oldDir, newDir, appName string, items []string) error {
	stage, err := os.MkdirTemp(appDataDir, "."+strings.ReplaceAll(appName, " ", "-")+"-migrate-*")
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stage)
		}
	}()
	if err := os.Chmod(stage, 0o700); err != nil {
		return err
	}
	for _, item := range items {
		if err := copyItem(filepath.Join(oldDir, item), filepath.Join(stage, item), item == "credentials.json"); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, newDir); err != nil {
		// Another process may have created newDir concurrently.
		if _, statErr := os.Stat(newDir); statErr == nil {
			return fmt.Errorf("target config directory appeared during migration: %w", err)
		}
		return err
	}
	committed = true
	return nil
}

func migrateIntoExistingDir(oldDir, newDir string, items []string) error {
	marker := filepath.Join(newDir, migrationMarker)
	if err := writeMarker(marker); err != nil {
		return err
	}
	for _, item := range items {
		dst := filepath.Join(newDir, item)
		exists, err := fileExists(dst)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := copyItemAtomic(filepath.Join(oldDir, item), dst, newDir, item == "credentials.json"); err != nil {
			return err
		}
	}
	if err := os.Remove(marker); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func writeMarker(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

func fileExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func copyItemAtomic(src, dst, parentDir string, forceSecretMode bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		tmp, err := os.MkdirTemp(parentDir, "."+filepath.Base(dst)+".migrate-*")
		if err != nil {
			return err
		}
		committed := false
		defer func() {
			if !committed {
				_ = os.RemoveAll(tmp)
			}
		}()
		if err := copyDir(src, tmp, info.Mode().Perm()); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
		committed = true
		return nil
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	mode := info.Mode().Perm()
	if forceSecretMode {
		mode = 0o600
	}
	tmp, err := os.CreateTemp(parentDir, "."+filepath.Base(dst)+".migrate-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := writeCopy(src, tmp, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	committed = true
	return nil
}

func copyItem(src, dst string, forceSecretMode bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copyDir(src, dst, info.Mode().Perm())
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	mode := info.Mode().Perm()
	if forceSecretMode {
		mode = 0o600
	}
	return copyFile(src, dst, mode)
}

func copyDir(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(dst, mode); err != nil {
		return err
	}
	if err := os.Chmod(dst, mode); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		info, err := os.Lstat(srcPath)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := copyDir(srcPath, dstPath, info.Mode().Perm()); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := copyFile(srcPath, dstPath, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, mode fs.FileMode) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	return writeCopy(src, f, mode)
}

func writeCopy(src string, dst *os.File, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		_ = dst.Close()
		return err
	}
	defer in.Close()
	if _, err := io.Copy(dst, in); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Chmod(mode); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}
