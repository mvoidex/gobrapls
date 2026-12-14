package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// Both nightlies and numbered previews are GitHub prereleases. The tag
// selects the channel, and the asset determines platform availability.
type githubRelease struct {
	Tag         string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool
	Assets      []githubAsset
}

type githubAsset struct {
	Name, State, Digest string
}

// availableUpdate returns a zero archive when the newest compatible release
// would keep or downgrade the installed version.
func availableUpdate(ctx context.Context, current version, nightly bool) (toolArchive, error) {
	releases, err := listReleases(ctx)
	if err != nil {
		return toolArchive{}, err
	}
	latest, asset, err := latestRelease(releases, macArchives[runtime.GOARCH].name, nightly)
	if err != nil {
		return toolArchive{}, err
	}
	newer, err := latest.upgrades(current, releases)
	if err != nil || !newer {
		return toolArchive{}, err
	}
	return asset.archive(latest.tag)
}

func listReleases(ctx context.Context) ([]githubRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var releases []githubRelease
	for page := 1; ; page++ {
		items, more, err := releasePage(ctx, page)
		if err != nil {
			return nil, fmt.Errorf("list GobraTools releases (page %d): %w", page, err)
		}
		releases = append(releases, items...)
		if !more {
			return releases, nil
		}
	}
}

func releasePage(ctx context.Context, page int) ([]githubRelease, bool, error) {
	url := fmt.Sprintf("https://api.github.com/repos/viperproject/gobra-ide/releases?per_page=100&page=%d", page)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("GitHub API: %s", res.Status)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, false, err
	}
	var releases []githubRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return nil, false, err
	}
	if releases == nil {
		return nil, false, errors.New("expected a GitHub release list, got null")
	}
	return releases, strings.Contains(res.Header.Get("Link"), `rel="next"`), nil
}

func latestRelease(releases []githubRelease, name string, nightly bool) (version, githubAsset, error) {
	var latest version
	var asset githubAsset
	for _, r := range releases {
		v, ok := parseVersion(r.Tag)
		if r.Draft || !ok || v.isNightly() != nightly {
			continue
		}
		if latest.tag != "" && !v.after(latest) {
			continue
		}
		if a, found := r.asset(name); found {
			latest, asset = v, a
		}
	}
	if latest.tag == "" {
		channel := "numbered"
		if nightly {
			channel = "nightly"
		}
		return version{}, githubAsset{}, fmt.Errorf("no %s GobraTools release with %s", channel, name)
	}
	return latest, asset, nil
}

func (r githubRelease) asset(name string) (githubAsset, bool) {
	for _, a := range r.Assets {
		if a.Name == name && a.State == "uploaded" {
			return a, true
		}
	}
	return githubAsset{}, false
}

func (a githubAsset) archive(tag string) (toolArchive, error) {
	digest, ok := strings.CutPrefix(a.Digest, "sha256:")
	sum, err := hex.DecodeString(digest)
	if !ok || err != nil || len(sum) != sha256.Size {
		return toolArchive{}, fmt.Errorf("missing or invalid SHA-256 for %s in %s", a.Name, tag)
	}
	return toolArchive{tag: tag, name: a.Name, digest: strings.ToLower(digest)}, nil
}
