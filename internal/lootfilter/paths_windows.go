//go:build windows

package lootfilter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// userDocumentsDir resolves the active Windows Documents folder via FOLDERID_Documents
// (correctly tracking OneDrive Folder Backup redirection on Windows 10/11), falling back
// to %USERPROFILE%\Documents if the Shell API is unavailable.
func userDocumentsDir() (string, error) {
	if docDir, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0); err == nil && docDir != "" {
		return docDir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, "Documents"), nil
}

// resolveRealPath resolves both Windows symlinks AND NTFS directory junctions (which Go 1.23+'s
// filepath.EvalSymlinks no longer follows because mount points carry ModeIrregular).
func resolveRealPath(p string) (string, error) {
	u16, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return filepath.EvalSymlinks(p)
	}
	h, err := windows.CreateFile(
		u16,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return filepath.EvalSymlinks(p)
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 260)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return filepath.EvalSymlinks(p)
		}
		if int(n) < len(buf) {
			resolved := windows.UTF16ToString(buf[:n])
			resolved = strings.TrimPrefix(resolved, `\\?\UNC\`)
			if strings.HasPrefix(resolved, `\\?\`) {
				resolved = strings.TrimPrefix(resolved, `\\?\`)
			}
			return resolved, nil
		}
		buf = make([]uint16, n+1)
	}
}
