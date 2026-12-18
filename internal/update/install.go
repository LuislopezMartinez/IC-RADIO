package update

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var packageFiles = []string{
	"ic-radio.exe", "ic-radio-server.exe", "ic-radio-updater.exe",
	"runtime/wdsp.dll", "runtime/libfftw3-3.dll",
}

func Apply(target, source, work string) (err error) {
	target, source, work = filepath.Clean(target), filepath.Clean(source), filepath.Clean(work)
	if !filepath.IsAbs(target) || !filepath.IsAbs(source) || filepath.Dir(work) != filepath.Dir(target) ||
		!strings.HasPrefix(filepath.Base(work), ".ic-radio-update-") ||
		!within(filepath.Join(work, "payload"), source) || !portablePackageAt(target) || !portablePackageAt(source) {
		return fmt.Errorf("invalid portable installation paths")
	}
	if err := ensureServerStopped(target); err != nil {
		return err
	}
	defer os.RemoveAll(work)
	backup, err := os.MkdirTemp(filepath.Dir(target), ".ic-radio-backup-")
	if err != nil {
		return err
	}
	var backedUp, installed []string
	defer func() {
		if err != nil {
			var rollback error
			for _, name := range installed {
				rollback = errors.Join(rollback, os.Remove(filepath.Join(target, name)))
			}
			for _, name := range backedUp {
				rollback = errors.Join(rollback, os.Rename(filepath.Join(backup, name), filepath.Join(target, name)))
			}
			if rollback != nil {
				err = errors.Join(err, fmt.Errorf("restore from %s: %w", backup, rollback))
				return
			}
		}
		_ = os.RemoveAll(backup)
	}()
	files := packageFiles
	const opusRuntime = "runtime/libopus.dll"
	if info, statErr := os.Stat(filepath.Join(source, opusRuntime)); statErr == nil && info.Mode().IsRegular() {
		files = append(append([]string(nil), files...), opusRuntime)
	}
	for _, name := range files {
		old := filepath.Join(backup, name)
		if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(target, name), old); err == nil {
			backedUp = append(backedUp, name)
		} else if name != opusRuntime || !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("back up %s: %w", name, err)
		}
		if err := os.Rename(filepath.Join(source, name), filepath.Join(target, name)); err != nil {
			return fmt.Errorf("install %s: %w", name, err)
		}
		installed = append(installed, name)
	}
	command := exec.Command(filepath.Join(target, "ic-radio.exe"))
	command.Dir = target
	if err := command.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	select {
	case err := <-exited:
		return fmt.Errorf("IC-RADIO exited immediately: %v", err)
	case <-time.After(3 * time.Second):
		return nil
	}
}
