package gobra

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/build"
	"go/scanner"
	"go/token"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// sourceDirectory records opt-in before build filtering. A directory with only
// disabled markers must not fall back to verifying all its unmarked files.
type sourceDirectory struct {
	path                string
	gobraFiles          []string // Basenames including tests, for marker-free selection.
	marked              []string
	unmarkedAnnotations []string
}

func readSourceDirectory(dir string) (sourceDirectory, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return sourceDirectory{}, err
	}
	return scanSources(dir, entries)
}

func scanSources(dir string, entries []os.DirEntry) (sourceDirectory, error) {
	sources := sourceDirectory{path: dir}
	for _, entry := range entries {
		name := entry.Name()
		ext := filepath.Ext(name)
		if !entry.Type().IsRegular() || (ext != ".go" && ext != ".gobra") {
			continue
		}
		if ext == ".gobra" {
			sources.gobraFiles = append(sources.gobraFiles, name)
		}
		if isTest(name) || ignoredName(name) {
			continue
		}
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return sourceDirectory{}, err
		}
		switch classifySource(ext, data) {
		case markedSource:
			sources.marked = append(sources.marked, path)
		case annotatedSource:
			sources.unmarkedAnnotations = append(sources.unmarkedAnnotations, path)
		case plainSource:
			continue
		}
	}
	return sources, nil
}

func ignoredName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// The strongest comment in a file wins, regardless of its position.
type sourceKind int

const (
	plainSource sourceKind = iota
	annotatedSource
	markedSource
)

// classifySource looks for actual comments so a quoted marker cannot opt in
// a file. A .gobra file can contain contracts without any annotation comments.
func classifySource(ext string, data []byte) sourceKind {
	kind := plainSource
	if ext == ".gobra" {
		kind = annotatedSource
	}
	if !bytes.Contains(data, []byte("+gobra")) && !bytes.ContainsRune(data, '@') {
		return kind
	}
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(data)), data, nil, scanner.ScanComments)
	for kind != markedSource {
		_, tok, comment := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT {
			kind = max(kind, commentKind(comment))
		}
	}
	return kind
}

func commentKind(comment string) sourceKind {
	body := strings.TrimSpace(comment[2:])
	if strings.HasPrefix(comment, "//") && body == "+gobra" {
		return markedSource
	}
	if strings.HasPrefix(body, "@") {
		return annotatedSource
	}
	return plainSource
}

// A markedPackage has at least one active input, all from one directory.
// A malformed package clause gives the file its own group named by basename.
type markedPackage struct {
	name   string
	inputs Package
}

func (d sourceDirectory) markedPackages(ctx context.Context) ([]markedPackage, error) {
	for _, path := range d.unmarkedAnnotations {
		slog.Warn("Skipping annotated file without // +gobra", "file", path)
	}
	if len(d.marked) == 0 {
		return nil, nil
	}
	listed, err := listGoPackage(ctx, d.path)
	if err != nil {
		return nil, err
	}
	groups, err := d.groupMarked(listed)
	if err != nil {
		return nil, err
	}
	return bindMarkedPackages(ctx, d.path, groups, listed.Module)
}

func (d sourceDirectory) groupMarked(listed goPackage) (map[string][]string, error) {
	groups := make(map[string][]string)
	for _, path := range d.marked {
		included, err := listed.matchesBuild(path)
		if err != nil {
			return nil, fmt.Errorf("check build constraints for %s: %w", path, err)
		}
		if !included {
			slog.Warn("Skipping marked file excluded by build constraints", "file", path)
			continue
		}
		name := listed.sourcePackage(path)
		if name == "" {
			// Give Gobra the broken file on its own for a source diagnostic.
			name = filepath.Base(path)
		}
		groups[name] = append(groups[name], path)
	}
	return groups, nil
}

func (p goPackage) matchesBuild(path string) (bool, error) {
	if filepath.Ext(path) == ".gobra" {
		return matchesGobraBuild(path)
	}
	name := filepath.Base(path)
	if slices.Contains(p.GoFiles, name) || slices.Contains(p.CgoFiles, name) {
		return true, nil
	}
	// With -e a malformed build expression can leave a partial listing.
	if p.Error != nil && !slices.Contains(p.IgnoredGoFiles, name) {
		return false, errors.New(p.Error.Err)
	}
	return false, nil
}

// MatchFile recognizes Go extensions. Use the equivalent Go basename for
// platform suffixes and read build constraints from the real .gobra file.
func matchesGobraBuild(path string) (bool, error) {
	buildContext := build.Default
	buildContext.BuildTags = []string{"gobra"}
	buildContext.OpenFile = func(string) (io.ReadCloser, error) { return os.Open(path) }
	name := strings.TrimSuffix(filepath.Base(path), ".gobra") + ".go"
	return buildContext.MatchFile(filepath.Dir(path), name)
}

func bindMarkedPackages(ctx context.Context, dir string, groups map[string][]string, module goModule) ([]markedPackage, error) {
	var packages []markedPackage
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		pkg, err := withModule(ctx, dir, groups[name], module)
		if err != nil {
			return nil, err
		}
		packages = append(packages, markedPackage{name: name, inputs: pkg})
	}
	return packages, nil
}
