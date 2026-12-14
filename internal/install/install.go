// Package install manages the macOS GobraTools bundle and its Homebrew JVM.
package install

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// Tools holds the local paths used to run Gobra. Boogie can be absent in a
// manual installation that only uses the Silicon backend.
type Tools struct {
	Java, Server, Z3, Boogie string
}

// Locate reads the installed tool paths without running Homebrew.
func Locate() (Tools, error) {
	l, err := locations()
	if err != nil {
		return Tools{}, err
	}
	tools, err := locateBundle(l.root)
	if err != nil {
		return Tools{}, fmt.Errorf("GobraTools are missing or incomplete in %s. Run gobrapls install", l.root)
	}
	tools.Java, err = locateJava(l.state)
	if err != nil {
		return Tools{}, err
	}
	return tools, nil
}

// Options selects the GobraTools bundle for [Install].
type Options struct {
	Nightly   bool // Select the latest nightly instead of the bundled pin.
	Reinstall bool // Force replacement, even for an older or identical version.
}

// Install provisions Java and GobraTools and reports whether it reused both.
// With zero options, it keeps a working bundle or installs the pinned version.
func Install(ctx context.Context, opts Options) (bool, error) {
	l, err := locations()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(l.state, 0700); err != nil {
		return false, err
	}
	lock, err := l.lock()
	if err != nil {
		return false, err
	}
	defer func() { _ = lock.Close() }()
	if err := l.restoreOriginal(); err != nil {
		return false, err
	}
	reusedJava, err := ensureJava(ctx, l.state)
	if err != nil {
		return false, err
	}
	reusedBundle, err := l.ensureBundle(ctx, opts)
	return reusedJava && reusedBundle, err
}

// UpdateResult reports the installed tags before and after a successful update.
// Equal tags mean that no newer bundle was available on the requested channel.
type UpdateResult struct {
	Previous, Current string
}

// Update upgrades managed GobraTools without provisioning Java. It selects
// numbered releases including previews, or nightly builds if nightly is true.
func Update(ctx context.Context, nightly bool) (UpdateResult, error) {
	l, err := locations()
	if err != nil {
		return UpdateResult{}, err
	}
	lock, err := l.lock()
	if errors.Is(err, os.ErrNotExist) {
		return UpdateResult{}, errors.New("no managed GobraTools installation, run gobrapls install (use --reinstall for a manual installation)")
	}
	if err != nil {
		return UpdateResult{}, err
	}
	defer func() { _ = lock.Close() }()
	current, err := l.installedVersion()
	if err != nil {
		return UpdateResult{}, err
	}
	active, err := l.updateBundle(ctx, current, nightly)
	if err != nil {
		return UpdateResult{}, err
	}
	return UpdateResult{Previous: current.tag, Current: active}, nil
}

// Uninstall removes managed GobraTools and restores a displaced manual bundle.
// It removes Java when the saved record marks it as owned, including after an
// interrupted Homebrew install.
func Uninstall(ctx context.Context) error {
	l, err := locations()
	if err != nil {
		return err
	}
	lock, err := l.lock()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := uninstallJava(ctx, l.state); err != nil {
		return err
	}
	return l.uninstallBundle()
}

type layout struct {
	root, state string
}

func locations() (layout, error) {
	if _, ok := macArchives[runtime.GOARCH]; runtime.GOOS != "darwin" || !ok {
		return layout{}, fmt.Errorf("GobraTools installation supports macOS on Intel and Apple Silicon, got %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return layout{}, err
	}
	if !filepath.IsAbs(home) {
		return layout{}, errors.New("expected an absolute home directory")
	}
	share := filepath.Join(home, ".local", "share")
	return layout{filepath.Join(share, "gobra"), filepath.Join(share, ".gobrapls")}, nil
}

// Lock the private directory itself. A process exit releases the lock, and
// independent editor sessions can continue to read the published tools.
func (l layout) lock() (*os.File, error) {
	dir, err := os.Open(l.state)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = dir.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("another gobrapls install, update or uninstall is running")
		}
		return nil, err
	}
	return dir, nil
}

func checkFile(path string, executable bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || (executable && info.Mode().Perm()&0111 == 0) {
		return fmt.Errorf("unusable file %s", path)
	}
	return nil
}

func removeIfExists(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func removeTemp(path string) {
	if err := removeIfExists(path); err != nil {
		slog.Warn("Cannot remove temporary file", "path", path, "error", err)
	}
}
