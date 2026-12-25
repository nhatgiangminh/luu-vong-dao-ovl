//go:build !windows

package lootfilter

import (
	"fmt"
	"os"
	"path/filepath"
)

func userDocumentsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, "Documents"), nil
}

func resolveRealPath(p string) (string, error) {
	return filepath.EvalSymlinks(p)
}
