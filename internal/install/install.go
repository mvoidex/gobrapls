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
	"strings"
	"syscall"
)

type Tools struct {
	Java, Server, Z3, Boogie string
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

func paths(dir string) Tools {
	return Tools{
		Server: filepath.Join(dir, "server", "server.jar"),
		Z3:     filepath.Join(dir, "z3", "bin", "z3"),
		Boogie: filepath.Join(dir, "boogie", "Binaries", "Boogie"),
	}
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

func checkTools(dir string) error {
	p := paths(dir)
	// The Silicon backend uses the server and Z3. A manual installation may
	// omit the optional Carbon backend's Boogie executable.
	return errors.Join(checkFile(p.Server, false), checkFile(p.Z3, true))
}

// Locate only reads local files. Starting an editor must never install software.
func Locate() (Tools, error) {
	l, err := locations()
	if err != nil {
		return Tools{}, err
	}
	if err := checkTools(l.root); err != nil {
		return Tools{}, fmt.Errorf("GobraTools are missing or incomplete in %s. Run gobrapls install", l.root)
	}
	state, err := readJava(l.state)
	if err != nil {
		return Tools{}, err
	}
	if state.Java == "" || checkFile(state.Java, true) != nil {
		return Tools{}, fmt.Errorf("the Homebrew formula %s is not configured; run gobrapls install", formula)
	}
	tools := paths(l.root)
	tools.Java = state.Java
	return tools, nil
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
			return nil, errors.New("another gobrapls install or uninstall is running")
		}
		return nil, err
	}
	return dir, nil
}

// A manual installation displaced by --reinstall is restored on uninstall,
// including after an interruption between moving it and publishing the link.
func (l layout) restoreOriginal() error {
	if _, err := os.Lstat(l.root); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err := os.Rename(filepath.Join(l.state, "original"), l.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (l layout) managedTarget() string {
	target, err := os.Readlink(l.root)
	if err == nil && filepath.Dir(target) == l.state && strings.HasPrefix(filepath.Base(target), "tools-") {
		return target
	}
	return ""
}

func removeTemp(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("Cannot remove temporary file", "path", path, "error", err)
	}
}

func (l layout) publish(bundle string) error {
	next := filepath.Join(l.state, "next")
	if err := os.Remove(next); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Symlink(bundle, next); err != nil {
		return err
	}
	defer removeTemp(next)
	if l.managedTarget() == "" {
		if _, err := os.Lstat(l.root); err == nil {
			backup := filepath.Join(l.state, "original")
			if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("cannot back up %s: %s already exists or is inaccessible", l.root, backup)
			}
			if err := os.Rename(l.root, backup); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Rename(next, l.root); err != nil {
		return errors.Join(err, l.restoreOriginal())
	}
	return nil
}

func (l layout) cleanOldBundles() error {
	active := l.managedTarget()
	entries, err := os.ReadDir(l.state)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(l.state, entry.Name())
		if entry.IsDir() && strings.HasPrefix(entry.Name(), "tools-") && path != active {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// Install returns true when both tools and Java were already available.
func Install(ctx context.Context, reinstall bool) (bool, error) {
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
	state, err := readJava(l.state)
	if err != nil {
		return false, err
	}
	javaReady, err := ensureJava(ctx, l.state, state)
	if err != nil {
		return false, err
	}
	prefix := "tools-" + release + "-" + runtime.GOARCH + "-"
	current := l.managedTarget()
	if !reinstall && (current == "" || strings.HasPrefix(filepath.Base(current), prefix)) && checkTools(l.root) == nil {
		return javaReady, l.cleanOldBundles()
	}

	bundle, err := os.MkdirTemp(l.state, prefix)
	if err != nil {
		return false, err
	}
	if err := downloadTools(ctx, bundle); err != nil {
		return false, errors.Join(err, os.RemoveAll(bundle))
	}
	if err := l.publish(bundle); err != nil {
		return false, errors.Join(err, os.RemoveAll(bundle))
	}
	return false, l.cleanOldBundles()
}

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
	state, err := readJava(l.state)
	if err != nil {
		return err
	}
	if err := uninstallJava(ctx, state); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(l.state, "java.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if l.managedTarget() != "" {
		if err := os.Remove(l.root); err != nil {
			return err
		}
	}
	if err := l.restoreOriginal(); err != nil {
		return err
	}
	return l.cleanOldBundles()
}
