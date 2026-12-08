//go:build mage

// Package main provides the project's Mage targets.
package main

import (
	"os"
	"path/filepath"

	"github.com/magefile/mage/mg"
	"github.com/magefile/mage/sh"
)

const binary = "build/gobrapls"

// Build compiles gobrapls into build/gobrapls.
func Build() error {
	return sh.RunV("go", "build", "-o", binary, "./cmd/gobrapls")
}

// Install builds gobrapls and copies it to ~/.local/bin.
func Install() error {
	mg.Deps(Build)

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return sh.Run("install", "-m", "755", binary, filepath.Join(dir, "gobrapls"))
}
