package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	CurrentVersion = "v2.0.0"
	RepoOwner      = "Syntheticlight"
	RepoName       = "CFmcp"
	GitHubAPIURL   = "https://api.github.com/repos/Syntheticlight/CFmcp/releases/latest"
	CacheTTL       = 6 * time.Hour
)

// UpdateInfo holds the latest release metadata and status.
type UpdateInfo struct {
	CurrentVersion string    `json:"current_version"`
	LatestVersion  string    `json:"latest_version"`
	HasUpdate      bool      `json:"has_update"`
	ReleaseURL     string    `json:"release_url"`
	ReleaseName    string    `json:"release_name"`
	PublishedAt    time.Time `json:"published_at"`
	CheckedAt      time.Time `json:"checked_at"`
	CheckError     string    `json:"check_error,omitempty"`
}

var (
	checkMu    sync.Mutex // serialize remote checks without blocking cached readers
	mu         sync.RWMutex
	cachedInfo = UpdateInfo{
		CurrentVersion: CurrentVersion,
		LatestVersion:  CurrentVersion,
		HasUpdate:      false,
		ReleaseURL:     fmt.Sprintf("https://github.com/%s/%s/releases", RepoOwner, RepoName),
	}
	lastChecked time.Time
)

// GetInfo returns the cached or current update status.
func GetInfo() UpdateInfo {
	mu.RLock()
	defer mu.RUnlock()
	return cachedInfo
}

// Check checks for updates from GitHub Releases API with memory caching.
func Check(ctx context.Context, force bool) UpdateInfo {
	checkMu.Lock()
	defer checkMu.Unlock()

	mu.RLock()
	info, checked := cachedInfo, lastChecked
	mu.RUnlock()
	cacheTTL := CacheTTL
	if info.CheckError != "" {
		cacheTTL = time.Minute
	}
	if !force && !checked.IsZero() && time.Since(checked) < cacheTTL {
		return info
	}
	info.CheckedAt = time.Now()
	info.CheckError = ""
	defer func() {
		// Client cancellations should not poison the shared update cache.
		if ctx.Err() != nil {
			return
		}
		mu.Lock()
		cachedInfo = info
		lastChecked = time.Now()
		mu.Unlock()
	}()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, GitHubAPIURL, nil)
	if err != nil {
		info.CheckError = err.Error()
		return info
	}

	req.Header.Set("User-Agent", "CFmcp/"+CurrentVersion)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		info.CheckError = err.Error()
		return info
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		info.CheckError = fmt.Sprintf("GitHub API status %d", resp.StatusCode)
		return info
	}

	var ghRelease struct {
		TagName     string    `json:"tag_name"`
		Name        string    `json:"name"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&ghRelease); err != nil {
		info.CheckError = err.Error()
		return info
	}

	latestTag := strings.TrimSpace(ghRelease.TagName)
	if latestTag != "" {
		info.LatestVersion = latestTag
		info.ReleaseName = ghRelease.Name
		info.ReleaseURL = ghRelease.HTMLURL
		info.PublishedAt = ghRelease.PublishedAt
		info.HasUpdate = IsNewerVersion(CurrentVersion, latestTag)
	}

	return info
}

// StartBackgroundChecker launches a non-blocking background check on startup
// and periodically until ctx is cancelled.
func StartBackgroundChecker(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		// Initial check after short delay (let server bind port first)
		delay := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			delay.Stop()
			return
		case <-delay.C:
		}

		info := Check(ctx, true)
		if info.HasUpdate {
			log.Printf("[UPDATE] A new release %s is available! (Current: %s). Download: %s",
				info.LatestVersion, info.CurrentVersion, info.ReleaseURL)
		}

		// Periodic check every 6 hours
		ticker := time.NewTicker(CacheTTL)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				info := Check(ctx, false)
				if info.HasUpdate {
					log.Printf("[UPDATE] A new release %s is available! (Current: %s). Download: %s",
						info.LatestVersion, info.CurrentVersion, info.ReleaseURL)
				}
			}
		}
	}()
}

// IsNewerVersion returns true if latest is semantically newer than current.
func IsNewerVersion(current, latest string) bool {
	c := cleanVersion(current)
	l := cleanVersion(latest)
	return compareVersions(c, l) < 0
}

func cleanVersion(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if base, _, ok := strings.Cut(v, "+"); ok {
		v = base
	}
	return v
}

// compareVersions returns -1 if v1 < v2, 1 if v1 > v2, 0 if equal.
func compareVersions(v1, v2 string) int {
	base1, pre1, hasPre1 := strings.Cut(v1, "-")
	base2, pre2, hasPre2 := strings.Cut(v2, "-")

	parts1 := strings.Split(base1, ".")
	parts2 := strings.Split(base2, ".")

	maxLen := len(parts1)
	if len(parts2) > maxLen {
		maxLen = len(parts2)
	}

	for i := 0; i < maxLen; i++ {
		var n1, n2 int
		if i < len(parts1) {
			_, _ = fmt.Sscanf(parts1[i], "%d", &n1)
		}
		if i < len(parts2) {
			_, _ = fmt.Sscanf(parts2[i], "%d", &n2)
		}
		if n1 < n2 {
			return -1
		}
		if n1 > n2 {
			return 1
		}
	}

	switch {
	case !hasPre1 && hasPre2:
		return 1
	case hasPre1 && !hasPre2:
		return -1
	case hasPre1 && hasPre2:
		if pre1 < pre2 {
			return -1
		}
		if pre1 > pre2 {
			return 1
		}
	}
	return 0
}
