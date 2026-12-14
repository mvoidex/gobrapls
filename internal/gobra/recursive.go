package gobra

import (
	"context"
	"os"
	"path/filepath"
	"slices"
)

// recursivePackages includes the requested root even when it has a go.mod.
// Child modules must be targeted separately.
func recursivePackages(ctx context.Context, root, dir string) ([]markedPackage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if dir != root && hasModule(entries) {
		return nil, nil
	}
	sources, err := scanSources(dir, entries)
	if err != nil {
		return nil, err
	}
	packages, err := sources.markedPackages(ctx)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || skipDirectory(entry.Name()) {
			continue
		}
		children, err := recursivePackages(ctx, root, filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		packages = append(packages, children...)
	}
	return packages, nil
}

func hasModule(entries []os.DirEntry) bool {
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return entry.Name() == "go.mod" && !entry.IsDir()
	})
}

func skipDirectory(name string) bool {
	return name == "vendor" || name == "testdata" || ignoredName(name)
}
