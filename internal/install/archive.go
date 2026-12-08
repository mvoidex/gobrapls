package install

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const release = "v3.1.2"

// Digests published with the corresponding viperproject/gobra-ide release assets.
var macArchives = map[string]struct{ name, digest string }{
	"arm64": {"GobraToolsMacARM.zip", "267497125516d1f5397e499773bb553e8cd454dad6b5cad791128d9e388c024d"},
	"amd64": {"GobraToolsMac.zip", "be041f5998d9c5dad660db6830808421becf5c600bd7beb06ce8faa06422a3b9"},
}

func downloadTools(ctx context.Context, dest string) (err error) {
	asset := macArchives[runtime.GOARCH]
	url := "https://github.com/viperproject/gobra-ide/releases/download/" + release + "/" + asset.name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	slog.Info("Downloading GobraTools", "release", release, "archive", asset.name)
	client := http.Client{Timeout: 10 * time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", asset.name, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", asset.name, res.Status)
	}

	archive, err := os.CreateTemp(dest, ".download-*")
	if err != nil {
		return err
	}
	defer removeTemp(archive.Name())
	defer func() {
		if closeErr := archive.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(archive, hash), res.Body)
	if err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != asset.digest {
		return fmt.Errorf("SHA-256 mismatch for %s", asset.name)
	}
	z, err := zip.NewReader(archive, n)
	if err != nil {
		return err
	}
	for _, entry := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := extract(dest, entry); err != nil {
			return fmt.Errorf("extract %s: %w", entry.Name, err)
		}
	}
	return checkTools(dest)
}

func extract(dest string, entry *zip.File) error {
	name, err := filepath.Localize(strings.TrimSuffix(entry.Name, "/"))
	if err != nil || name == "." {
		return fmt.Errorf("invalid archive path %q", entry.Name)
	}
	path := filepath.Join(dest, name)
	if entry.FileInfo().IsDir() {
		return os.MkdirAll(path, 0755)
	}
	if !entry.Mode().IsRegular() {
		return fmt.Errorf("unsupported file mode %s", entry.Mode())
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	input, err := entry.Open()
	if err != nil {
		return err
	}
	defer func() { _ = input.Close() }()
	output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, entry.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
