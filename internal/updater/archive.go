// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxDownloadBytes  int64 = 256 << 20 // 256 MiB
	maxExtractedBytes int64 = 512 << 20 // 512 MiB
	maxZipEntries           = 10000
)

// ValidateZip inspects every entry of a zip archive to ensure it contains no
// path traversal, unsafe absolute paths, or oversized payloads before extraction.
func ValidateZip(zipPath string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	defer r.Close()
	if len(r.File) == 0 {
		return errors.New("empty update archive")
	}
	if len(r.File) > maxZipEntries {
		return fmt.Errorf("too many archive entries: %d", len(r.File))
	}
	var total uint64
	for _, f := range r.File {
		if err := validateArchiveEntryPath(f.Name); err != nil {
			return err
		}
		total += f.UncompressedSize64
		if total > uint64(maxExtractedBytes) {
			return errors.New("archive exceeds maximum extracted size")
		}
	}
	return nil
}

func validateArchiveEntryPath(name string) error {
	if name == "" {
		return errors.New("empty archive entry name")
	}
	if strings.ContainsRune(name, '\x00') {
		return errors.New("invalid NUL byte in archive entry")
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") {
		return fmt.Errorf("absolute path in archive: %q", name)
	}
	if len(name) >= 2 && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) && name[1] == ':' {
		return fmt.Errorf("drive-qualified path in archive: %q", name)
	}
	clean := filepath.ToSlash(filepath.Clean(strings.ReplaceAll(name, "\\", "/")))
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return fmt.Errorf("path traversal in archive: %q", name)
	}
	return nil
}

// ExtractZip extracts a zip archive into dstDir using pure Go with zip-slip
// protection, symlink containment, and total size limits.
func ExtractZip(zipPath, dstDir string) error {
	if err := ValidateZip(zipPath); err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	absRoot, err := filepath.Abs(dstDir)
	if err != nil {
		return err
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	var written int64
	for _, f := range r.File {
		rel := filepath.FromSlash(strings.ReplaceAll(f.Name, "\\", "/"))
		target := filepath.Join(absRoot, rel)
		if !isWithinDir(absRoot, target) {
			return fmt.Errorf("archive entry escapes destination: %q", f.Name)
		}
		info := f.FileInfo()
		mode := info.Mode()
		if mode.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if mode&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			linkData, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			linkTarget := string(linkData)
			if filepath.IsAbs(linkTarget) {
				return fmt.Errorf("absolute symlink in archive: %q", f.Name)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), linkTarget))
			if !isWithinDir(absRoot, resolved) {
				return fmt.Errorf("symlink escapes destination: %q -> %q", f.Name, linkTarget)
			}
			if err := os.Symlink(linkTarget, target); err != nil {
				return err
			}
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			rc.Close()
			return err
		}
		remaining := maxExtractedBytes - written
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		written += n
		if written > maxExtractedBytes {
			return errors.New("archive exceeds maximum extracted size")
		}
	}
	return nil
}

func isWithinDir(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
