package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const imageForbiddenRestartCooldown = 30 * time.Minute

// reserveImageForbiddenRestart persists the cooldown before stopping the
// monitor, so a still-forbidden image cannot create a systemd restart loop.
func reserveImageForbiddenRestart(profileDir string, now time.Time) (bool, error) {
	path := filepath.Join(profileDir, ".image-403-restart-at")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err == nil {
		previous, parseErr := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(data)))
		if parseErr == nil && now.Sub(previous) >= 0 && now.Sub(previous) < imageForbiddenRestartCooldown {
			return false, nil
		}
	}
	file, err := os.CreateTemp(profileDir, ".image-403-restart-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(now.UTC().Format(time.RFC3339Nano) + "\n"); err != nil {
		file.Close()
		return false, err
	}
	if err := file.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return false, err
	}
	return true, nil
}
