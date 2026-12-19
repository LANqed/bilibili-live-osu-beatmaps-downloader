package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	RepoOwner        = "LANqed"
	RepoName         = "bilibili-live-osu-beatmaps-downloader"
	RepoURL          = "https://github.com/" + RepoOwner + "/" + RepoName
	LatestReleaseAPI = "https://api.github.com/repos/" + RepoOwner + "/" + RepoName + "/releases/latest"
)

type Info struct {
	CurrentVersion string `json:"currentVersion"`
	CurrentCommit  string `json:"currentCommit,omitempty"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	ReleaseName    string `json:"releaseName,omitempty"`
	ReleaseNotes   string `json:"releaseNotes,omitempty"`
	ReleaseURL     string `json:"releaseUrl,omitempty"`
	DownloadURL    string `json:"downloadUrl,omitempty"`
	PublishedAt    string `json:"publishedAt,omitempty"`
	HasUpdate      bool   `json:"hasUpdate"`
	Checking       bool   `json:"checking"`
	LastCheckedAt  string `json:"lastCheckedAt,omitempty"`
	Error          string `json:"error,omitempty"`
	RepoURL        string `json:"repoUrl"`
}

type Checker struct {
	HTTPClient     *http.Client
	APIURL         string
	RepoURL        string
	CurrentVersion string
	CurrentCommit  string
}

func NewChecker(currentVersion, currentCommit string) *Checker {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = "dev"
	}
	return &Checker{
		HTTPClient:     &http.Client{Timeout: 10 * time.Second},
		APIURL:         LatestReleaseAPI,
		RepoURL:        RepoURL,
		CurrentVersion: strings.TrimSpace(currentVersion),
		CurrentCommit:  strings.TrimSpace(currentCommit),
	}
}

func (c *Checker) BaseInfo() Info {
	repoURL := c.RepoURL
	if repoURL == "" {
		repoURL = RepoURL
	}
	return Info{
		CurrentVersion: c.CurrentVersion,
		CurrentCommit:  c.CurrentCommit,
		RepoURL:        repoURL,
	}
}

func (c *Checker) Check(ctx context.Context) Info {
	info := c.BaseInfo()
	info.LastCheckedAt = time.Now().Format(time.RFC3339)

	apiURL := strings.TrimSpace(c.APIURL)
	if apiURL == "" {
		apiURL = LatestReleaseAPI
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		info.Error = fmt.Sprintf("创建更新请求失败: %v", err)
		return info
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", fmt.Sprintf("bilibili-osu-downloader/%s", c.CurrentVersion))

	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		info.Error = fmt.Sprintf("无法连接 GitHub 检查更新: %v", err)
		return info
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		info.Error = "仓库暂未发布任何 Release"
		return info
	}
	if resp.StatusCode == http.StatusForbidden {
		info.Error = "GitHub API 频率受限，请稍后再试"
		return info
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		info.Error = fmt.Sprintf("检查更新失败 (HTTP %d)", resp.StatusCode)
		return info
	}

	var release struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		Body        string `json:"body"`
		HTMLURL     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
		Assets      []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		info.Error = fmt.Sprintf("解析 Release 信息失败: %v", err)
		return info
	}

	info.LatestVersion = strings.TrimSpace(release.TagName)
	info.ReleaseName = strings.TrimSpace(release.Name)
	if info.ReleaseName == "" {
		info.ReleaseName = info.LatestVersion
	}
	info.ReleaseNotes = strings.TrimSpace(release.Body)
	info.ReleaseURL = strings.TrimSpace(release.HTMLURL)
	if info.ReleaseURL == "" {
		info.ReleaseURL = info.RepoURL + "/releases"
	}
	info.PublishedAt = strings.TrimSpace(release.PublishedAt)

	var exeURL, zipURL string
	for _, a := range release.Assets {
		lower := strings.ToLower(a.Name)
		if strings.HasSuffix(lower, ".exe") && exeURL == "" {
			exeURL = a.BrowserDownloadURL
		} else if strings.HasSuffix(lower, ".zip") && zipURL == "" {
			zipURL = a.BrowserDownloadURL
		}
	}
	if exeURL != "" {
		info.DownloadURL = exeURL
	} else if zipURL != "" {
		info.DownloadURL = zipURL
	} else {
		info.DownloadURL = info.ReleaseURL
	}

	info.HasUpdate = IsNewer(c.CurrentVersion, c.CurrentCommit, info.LatestVersion)
	return info
}

var (
	semverRe  = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)
	dateShaRe = regexp.MustCompile(`^v?(\d{4})\.(\d{2})\.(\d{2})-([0-9a-fA-F]{6,40})$`)
)

// IsNewer reports whether latestTag represents an update over currentVersion/currentCommit.
func IsNewer(currentVersion, currentCommit, latestTag string) bool {
	cur := strings.TrimSpace(currentVersion)
	lat := strings.TrimSpace(latestTag)
	if lat == "" {
		return false
	}
	if cur == "" || strings.EqualFold(cur, "dev") {
		return false
	}
	if strings.EqualFold(strings.TrimPrefix(cur, "v"), strings.TrimPrefix(lat, "v")) {
		return false
	}

	// If latest tag carries a commit SHA suffix matching our built commit, already up to date.
	if m := dateShaRe.FindStringSubmatch(lat); len(m) == 5 {
		latSha := strings.ToLower(m[4])
		curCommit := strings.ToLower(strings.TrimSpace(currentCommit))
		if curCommit != "" && (strings.HasPrefix(curCommit, latSha) || strings.HasPrefix(latSha, curCommit)) {
			return false
		}
	}

	// Semver vs semver
	if cm, lm := semverRe.FindStringSubmatch(cur), semverRe.FindStringSubmatch(lat); len(cm) == 4 && len(lm) == 4 {
		for i := 1; i <= 3; i++ {
			cv, _ := strconv.Atoi(cm[i])
			lv, _ := strconv.Atoi(lm[i])
			if lv != cv {
				return lv > cv
			}
		}
		return false
	}

	// Date-sha vs date-sha
	if cm, lm := dateShaRe.FindStringSubmatch(cur), dateShaRe.FindStringSubmatch(lat); len(cm) == 5 && len(lm) == 5 {
		curDate := cm[1] + cm[2] + cm[3]
		latDate := lm[1] + lm[2] + lm[3]
		if latDate != curDate {
			return latDate > curDate
		}
		return !strings.EqualFold(cm[4], lm[4])
	}

	// Local dev-<sha> build compared against a released tag with a different commit SHA
	if strings.HasPrefix(strings.ToLower(cur), "dev-") {
		curSha := strings.ToLower(strings.TrimPrefix(strings.ToLower(cur), "dev-"))
		if m := dateShaRe.FindStringSubmatch(lat); len(m) == 5 {
			latSha := strings.ToLower(m[4])
			if strings.HasPrefix(curSha, latSha) || strings.HasPrefix(latSha, curSha) {
				return false
			}
		}
		return true
	}

	// Different non-dev version formats (e.g. moving from date tag to semver tag)
	return true
}
