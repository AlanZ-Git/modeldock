package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Reject escapes and reparse/symlink ancestors before touching installation state.
func confinedPath(root, rel string) (string, error) {
	if rel == "" || rel == "." || filepath.IsAbs(rel) || strings.Contains(rel, ":") {
		return "", fmt.Errorf("invalid relative path")
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes installation")
	}
	target := filepath.Join(root, clean)
	for p := target; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("linked installation path refused: %s", p)
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	return target, nil
}
