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

type toolArchive struct {
	name, digest string
}

// Digests published with the corresponding viperproject/gobra-ide release assets.
var macArchives = map[string]toolArchive{
	"arm64": {"GobraToolsMacARM.zip", "267497125516d1f5397e499773bb553e8cd454dad6b5cad791128d9e388c024d"},
	"amd64": {"GobraToolsMac.zip", "be041f5998d9c5dad660db6830808421becf5c600bd7beb06ce8faa06422a3b9"},
}

func downloadTools(ctx context.Context, dest string) error {
	asset := macArchives[runtime.GOARCH]
	body, err := asset.open(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	return asset.unpack(ctx, dest, body)
}

func (a toolArchive) open(ctx context.Context) (io.ReadCloser, error) {
	url := "https://github.com/viperproject/gobra-ide/releases/download/" + release + "/" + a.name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	slog.Info("Downloading GobraTools", "release", release, "archive", a.name)
	client := http.Client{Timeout: 10 * time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", a.name, err)
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, fmt.Errorf("download %s: %s", a.name, res.Status)
	}
	return res.Body, nil
}

func (a toolArchive) unpack(ctx context.Context, dest string, src io.Reader) (err error) {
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
	size, err := a.copyVerified(archive, src)
	if err != nil {
		return err
	}
	if err := extractZIP(ctx, dest, archive, size); err != nil {
		return err
	}
	_, err = locateBundle(dest)
	return err
}

func (a toolArchive) copyVerified(dest io.Writer, src io.Reader) (int64, error) {
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(dest, hash), src)
	if err != nil {
		return 0, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != a.digest {
		return 0, fmt.Errorf("SHA-256 mismatch for %s", a.name)
	}
	return size, nil
}

func extractZIP(ctx context.Context, dest string, archive io.ReaderAt, size int64) error {
	z, err := zip.NewReader(archive, size)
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
	return nil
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
	return extractFile(path, entry)
}

func extractFile(path string, entry *zip.File) error {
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
