package tosu

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultURL = "http://127.0.0.1:24050/json"

	StateMainMenu    = 0
	StateEditing     = 1
	StatePlaying     = 2
	StateGameExit    = 3
	StateSongSelectE = 4
	StateSongSelect  = 5
	StateResult      = 7
	StateMultiLobby  = 11
	StateMultiRoom   = 12
	StateMultiSelect = 13
	StateMultiResult = 14
)

type Status struct {
	Connected    bool   `json:"connected"`
	State        int    `json:"state"`
	StateName    string `json:"stateName,omitempty"`
	BeatmapID    int64  `json:"beatmapId,omitempty"`
	BeatmapsetID int64  `json:"beatmapsetId,omitempty"`
	Artist       string `json:"artist,omitempty"`
	Title        string `json:"title,omitempty"`
	Difficulty   string `json:"difficulty,omitempty"`
	Error        string `json:"error,omitempty"`
}

type QueueCandidate struct {
	ID           string
	BeatmapID    int64
	BeatmapsetID int64
	Artist       string
	Title        string
}

type Client struct {
	HTTPClient *http.Client
}

func NewClient() *Client {
	return &Client{
		HTTPClient: &http.Client{Timeout: 1500 * time.Millisecond},
	}
}

func (c *Client) Fetch(ctx context.Context, rawURL string) Status {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		return Status{Connected: false, Error: "已禁用"}
	}

	reqCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return Status{Connected: false, Error: err.Error()}
	}

	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Status{Connected: false, Error: "未检测到 tosu"}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Status{Connected: false, Error: resp.Status}
	}

	var payload struct {
		// v1 (/json, gosumemory compatible)
		Menu *struct {
			State int `json:"state"`
			BM    struct {
				ID       int64 `json:"id"`
				Set      int64 `json:"set"`
				Metadata struct {
					Artist     string `json:"artist"`
					Title      string `json:"title"`
					Difficulty string `json:"difficulty"`
				} `json:"metadata"`
			} `json:"bm"`
		} `json:"menu"`

		// v2 (/json/v2 fallback)
		State *struct {
			Number int    `json:"number"`
			Name   string `json:"name"`
		} `json:"state"`
		Beatmap *struct {
			ID      int64  `json:"id"`
			Set     int64  `json:"set"`
			Artist  string `json:"artist"`
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"beatmap"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Status{Connected: false, Error: "解析 tosu JSON 失败"}
	}

	if payload.Menu != nil {
		st := Status{
			Connected:    true,
			State:        payload.Menu.State,
			StateName:    stateLabel(payload.Menu.State),
			BeatmapID:    max(0, payload.Menu.BM.ID),
			BeatmapsetID: max(0, payload.Menu.BM.Set),
			Artist:       strings.TrimSpace(payload.Menu.BM.Metadata.Artist),
			Title:        strings.TrimSpace(payload.Menu.BM.Metadata.Title),
			Difficulty:   strings.TrimSpace(payload.Menu.BM.Metadata.Difficulty),
		}
		return st
	}

	if payload.State != nil && payload.Beatmap != nil {
		st := Status{
			Connected:    true,
			State:        payload.State.Number,
			StateName:    stateLabel(payload.State.Number),
			BeatmapID:    max(0, payload.Beatmap.ID),
			BeatmapsetID: max(0, payload.Beatmap.Set),
			Artist:       strings.TrimSpace(payload.Beatmap.Artist),
			Title:        strings.TrimSpace(payload.Beatmap.Title),
			Difficulty:   strings.TrimSpace(payload.Beatmap.Version),
		}
		return st
	}

	return Status{Connected: false, Error: "不支持的 tosu JSON 格式"}
}

func stateLabel(state int) string {
	switch state {
	case StatePlaying:
		return "游玩中"
	case StateResult, StateMultiResult:
		return "结算界面"
	case StateSongSelect, StateSongSelectE, StateMultiSelect:
		return "选歌界面"
	case StateEditing:
		return "编辑器"
	case StateMultiLobby, StateMultiRoom:
		return "多人房间"
	case StateMainMenu:
		return "主界面"
	default:
		return "运行中"
	}
}

// Tracker watches tosu Status transitions and matches them against unplayed queue
// items to identify which song is currently playing and automatically mark finished
// or moved-on songs as played.
type Tracker struct {
	MinPlayDuration time.Duration

	activeID        string
	activeSetID     int64
	activeMapID     int64
	activeArtist    string
	activeTitle     string
	activeStartedAt time.Time
}

func NewTracker() *Tracker {
	return &Tracker{
		MinPlayDuration: 5 * time.Second,
	}
}

func (t *Tracker) minDuration() time.Duration {
	if t.MinPlayDuration > 0 {
		return t.MinPlayDuration
	}
	return 5 * time.Second
}

func (t *Tracker) clearActive() {
	t.activeID = ""
	t.activeSetID = 0
	t.activeMapID = 0
	t.activeArtist = ""
	t.activeTitle = ""
	t.activeStartedAt = time.Time{}
}

func (t *Tracker) Update(status Status, now time.Time, queue []QueueCandidate) (playingRequestID string, completedIDs []string) {
	if !status.Connected {
		return "", nil
	}

	// Ensure tracked activeID still exists in unplayed queue; if user manually removed it, clear tracking.
	if t.activeID != "" && !containsCandidate(queue, t.activeID) {
		t.clearActive()
	}

	matched, hasMatch := matchCandidate(status, queue)

	switch status.State {
	case StatePlaying:
		if t.activeID != "" {
			sameAsActive := (hasMatch && matched.ID == t.activeID) || t.matchesActiveBeatmap(status)
			if !sameAsActive {
				if now.Sub(t.activeStartedAt) >= t.minDuration() {
					completedIDs = append(completedIDs, t.activeID)
				}
				t.clearActive()
			}
		}

		if hasMatch {
			if t.activeID != matched.ID {
				t.activeID = matched.ID
				t.activeSetID = status.BeatmapsetID
				t.activeMapID = status.BeatmapID
				t.activeArtist = status.Artist
				t.activeTitle = status.Title
				t.activeStartedAt = now
			}
			return matched.ID, completedIDs
		}
		return "", completedIDs

	case StateResult, StateMultiResult:
		if t.activeID != "" {
			completedIDs = append(completedIDs, t.activeID)
			t.clearActive()
			return "", completedIDs
		}
		if hasMatch {
			completedIDs = append(completedIDs, matched.ID)
		}
		return "", completedIDs

	default:
		// Song select, main menu, etc.
		if t.activeID != "" {
			playedLongEnough := now.Sub(t.activeStartedAt) >= t.minDuration()
			if playedLongEnough && t.isDifferentBeatmap(status) {
				completedIDs = append(completedIDs, t.activeID)
				t.clearActive()
			} else if !playedLongEnough && t.isDifferentBeatmap(status) {
				t.clearActive()
			}
		}
		return "", completedIDs
	}
}

func (t *Tracker) matchesActiveBeatmap(status Status) bool {
	if t.activeSetID > 0 && status.BeatmapsetID > 0 {
		return t.activeSetID == status.BeatmapsetID
	}
	if t.activeMapID > 0 && status.BeatmapID > 0 {
		return t.activeMapID == status.BeatmapID
	}
	if t.activeTitle != "" && status.Title != "" {
		return strings.EqualFold(t.activeTitle, status.Title) && strings.EqualFold(t.activeArtist, status.Artist)
	}
	return false
}

func (t *Tracker) isDifferentBeatmap(status Status) bool {
	if status.BeatmapsetID > 0 && t.activeSetID > 0 {
		return status.BeatmapsetID != t.activeSetID
	}
	if status.BeatmapID > 0 && t.activeMapID > 0 {
		return status.BeatmapID != t.activeMapID
	}
	if status.Title != "" && t.activeTitle != "" {
		return !strings.EqualFold(status.Title, t.activeTitle)
	}
	return false
}

func containsCandidate(queue []QueueCandidate, id string) bool {
	for _, c := range queue {
		if c.ID == id {
			return true
		}
	}
	return false
}

func matchCandidate(status Status, queue []QueueCandidate) (QueueCandidate, bool) {
	if status.BeatmapsetID > 0 {
		for _, c := range queue {
			if c.BeatmapsetID > 0 && c.BeatmapsetID == status.BeatmapsetID {
				return c, true
			}
		}
	}
	if status.BeatmapID > 0 {
		for _, c := range queue {
			if c.BeatmapID > 0 && c.BeatmapID == status.BeatmapID {
				return c, true
			}
		}
	}
	if status.Title != "" && status.Artist != "" {
		for _, c := range queue {
			if c.Title != "" && c.Artist != "" &&
				strings.EqualFold(strings.TrimSpace(c.Title), status.Title) &&
				strings.EqualFold(strings.TrimSpace(c.Artist), status.Artist) {
				return c, true
			}
		}
	}
	return QueueCandidate{}, false
}
