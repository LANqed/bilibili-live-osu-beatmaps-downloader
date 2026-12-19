package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsNewer(t *testing.T) {
	tests := []struct {
		name   string
		cur    string
		commit string
		latest string
		want   bool
	}{
		{"semver newer", "v1.0.0", "", "v1.1.0", true},
		{"semver equal", "v1.1.0", "", "v1.1.0", false},
		{"semver older", "v1.2.0", "", "v1.1.0", false},
		{"date-sha newer date", "v2026.12.10-aaaaaaa", "", "v2026.12.19-bbbbbbb", true},
		{"date-sha same date new sha", "v2026.12.19-aaaaaaa", "", "v2026.12.19-bbbbbbb", true},
		{"date-sha same tag", "v2026.12.19-aaaaaaa", "", "v2026.12.19-aaaaaaa", false},
		{"date-sha older date", "v2026.12.19-aaaaaaa", "", "v2026.12.10-bbbbbbb", false},
		{"same commit matches date-sha", "v1.0.0", "bbbbbbb123456", "v2026.12.19-bbbbbbb", false},
		{"dev does not nag", "dev", "", "v1.0.0", false},
		{"dev-sha different commit", "dev-aaaaaaa", "aaaaaaa", "v2026.12.19-bbbbbbb", true},
		{"dev-sha same commit", "dev-bbbbbbb", "bbbbbbb", "v2026.12.19-bbbbbbb", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsNewer(tc.cur, tc.commit, tc.latest); got != tc.want {
				t.Fatalf("IsNewer(%q, %q, %q) = %v, want %v", tc.cur, tc.commit, tc.latest, got, tc.want)
			}
		})
	}
}

func TestCheckerFetchLatestRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"tag_name": "v2026.12.19-1234567",
			"name": "v2026.12.19-1234567",
			"body": "## 更新说明\n- 支持 osu114514 无空格点图\n- 新增更新追踪",
			"html_url": "https://github.com/LANqed/bilibili-live-osu-beatmaps-downloader/releases/tag/v2026.12.19-1234567",
			"published_at": "2026-12-19T12:00:00Z",
			"assets": [
				{
					"name": "bilibili-osu-downloader-windows-amd64.zip",
					"browser_download_url": "https://example.com/app.zip"
				},
				{
					"name": "bilibili-osu-downloader-windows-amd64.exe",
					"browser_download_url": "https://example.com/app.exe"
				}
			]
		}`))
	}))
	defer srv.Close()

	checker := NewChecker("v2026.12.10-abcdef0", "abcdef0")
	checker.APIURL = srv.URL
	checker.HTTPClient = srv.Client()

	info := checker.Check(context.Background())
	if info.Error != "" {
		t.Fatalf("unexpected error: %s", info.Error)
	}
	if !info.HasUpdate {
		t.Fatalf("expected HasUpdate=true, got %#v", info)
	}
	if info.LatestVersion != "v2026.12.19-1234567" || info.DownloadURL != "https://example.com/app.exe" {
		t.Fatalf("unexpected release info: %#v", info)
	}
	if info.ReleaseNotes == "" {
		t.Fatalf("expected release notes populated")
	}
}
