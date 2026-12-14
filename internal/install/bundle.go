package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

func (l layout) ensureBundle(ctx context.Context, opts Options) (bool, error) {
	target, err := l.managedTarget()
	if err != nil {
		return false, err
	}
	reuse := !opts.Reinstall && l.reusableBundle(target)
	if !opts.Nightly {
		if reuse {
			return true, l.cleanOldBundles()
		}
		return false, l.installArchive(ctx, macArchives[runtime.GOARCH])
	}
	var current version
	if reuse {
		current, err = bundleVersion(target)
		if err != nil {
			return false, err
		}
	}
	active, err := l.updateBundle(ctx, current, true)
	return err == nil && active == current.tag, err
}

// A plain install preserves updates and working manual installations.
func (l layout) reusableBundle(target string) bool {
	if target != "" && !strings.Contains(filepath.Base(target), "-"+runtime.GOARCH+"-") {
		return false
	}
	_, err := locateBundle(l.root)
	return err == nil
}

func (l layout) installedVersion() (version, error) {
	if _, err := locateBundle(l.root); err != nil {
		return version{}, fmt.Errorf("GobraTools are missing or incomplete, run gobrapls install: %w", err)
	}
	target, err := l.managedTarget()
	if err != nil {
		return version{}, err
	}
	return bundleVersion(target)
}

// Only decode a target identified by managedTarget. Nightly tags contain
// hyphens, so the complete architecture segment delimits the version.
func bundleVersion(target string) (version, error) {
	if target == "" {
		return version{}, errors.New("GobraTools were installed manually, run gobrapls install --reinstall to manage them")
	}
	name := strings.TrimPrefix(filepath.Base(target), "tools-")
	tag, suffix, ok := strings.Cut(name, "-"+runtime.GOARCH+"-")
	v, valid := parseVersion(tag)
	if !ok || suffix == "" || !valid {
		return version{}, fmt.Errorf("unrecognized GobraTools installation %s, run gobrapls install --reinstall", target)
	}
	return v, nil
}

// updateBundle returns the active tag, including when no upgrade was needed.
func (l layout) updateBundle(ctx context.Context, current version, nightly bool) (string, error) {
	archive, err := availableUpdate(ctx, current, nightly)
	if err != nil {
		return "", err
	}
	if archive.tag == "" {
		return current.tag, l.cleanOldBundles()
	}
	return archive.tag, l.installArchive(ctx, archive)
}

func (l layout) installArchive(ctx context.Context, archive toolArchive) error {
	if err := l.replaceBundle(ctx, archive); err != nil {
		return fmt.Errorf("install GobraTools %s: %w", archive.tag, err)
	}
	if err := l.cleanOldBundles(); err != nil {
		return fmt.Errorf("GobraTools %s is active, but cleanup failed: %w", archive.tag, err)
	}
	return nil
}

// A successful publish transfers the prepared directory to the public link.
// A later failure pruning old versions must leave this directory in place.
func (l layout) replaceBundle(ctx context.Context, archive toolArchive) (err error) {
	prefix := "tools-" + archive.tag + "-" + runtime.GOARCH + "-"
	bundle, err := os.MkdirTemp(l.state, prefix)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(bundle))
		}
	}()
	if err := archive.download(ctx, bundle); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return l.publish(bundle)
}

func (l layout) uninstallBundle() error {
	target, err := l.managedTarget()
	if err != nil {
		return err
	}
	if target != "" {
		if err := os.Remove(l.root); err != nil {
			return err
		}
	}
	if err := l.restoreOriginal(); err != nil {
		return err
	}
	return l.cleanOldBundles()
}

func (l layout) publish(bundle string) error {
	next := filepath.Join(l.state, "next")
	if err := removeIfExists(next); err != nil {
		return err
	}
	if err := os.Symlink(bundle, next); err != nil {
		return err
	}
	defer removeTemp(next)
	if err := l.backupOriginal(); err != nil {
		return err
	}
	if err := os.Rename(next, l.root); err != nil {
		return errors.Join(err, l.restoreOriginal())
	}
	return nil
}

func (l layout) backupOriginal() error {
	target, err := l.managedTarget()
	if err != nil || target != "" {
		return err
	}
	_, err = os.Lstat(l.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	backup := filepath.Join(l.state, "original")
	if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot back up %s: %s already exists or is inaccessible", l.root, backup)
	}
	return os.Rename(l.root, backup)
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

// A direct link into the private tools directory is managed. Its spelling can
// be absolute or relative to the public link's parent.
func (l layout) managedTarget() (string, error) {
	target, err := l.bundlePath(l.root)
	if err != nil {
		return "", err
	}
	dir, name := filepath.Split(strings.TrimRight(target, string(filepath.Separator)))
	if !strings.HasPrefix(name, "tools-") {
		return "", nil
	}
	parent, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	private, err := os.Stat(l.state)
	if err != nil {
		return "", err
	}
	if os.SameFile(parent, private) {
		return filepath.Join(l.state, name), nil
	}
	return "", nil
}

func (l layout) cleanOldBundles() error {
	references, err := l.referencedBundles()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(l.state)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "tools-") {
			continue
		}
		if err := l.removeUnusedBundle(entry, references); err != nil {
			return err
		}
	}
	return nil
}

// Either name can be a manual alias into a version directory. Follow both so
// the original remains usable while a replacement occupies the public name.
func (l layout) referencedBundles() ([]os.FileInfo, error) {
	original, err := l.bundlePath(filepath.Join(l.state, "original"))
	if err != nil {
		return nil, err
	}
	var references []os.FileInfo
	for _, path := range []string{l.root, original} {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		references = append(references, info)
	}
	return references, nil
}

// bundlePath interprets a saved manual symlink at the public location where
// it will be restored. An ordinary directory keeps its current path.
func (l layout) bundlePath(path string) (string, error) {
	target, err := os.Readlink(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.EINVAL) { // Absent or not a symlink.
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(target) {
		return target, nil
	}
	// Preserve ".." after symlink components for the filesystem to resolve.
	return filepath.Dir(l.root) + string(filepath.Separator) + target, nil
}

func (l layout) removeUnusedBundle(entry os.DirEntry, references []os.FileInfo) error {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	for _, ref := range references {
		if os.SameFile(info, ref) {
			return nil
		}
	}
	return os.RemoveAll(filepath.Join(l.state, entry.Name()))
}

func locateBundle(dir string) (Tools, error) {
	tools := Tools{
		Server: filepath.Join(dir, "server", "server.jar"),
		Z3:     filepath.Join(dir, "z3", "bin", "z3"),
		Boogie: filepath.Join(dir, "boogie", "Binaries", "Boogie"),
	}
	return tools, errors.Join(checkFile(tools.Server, false), checkFile(tools.Z3, true))
}
