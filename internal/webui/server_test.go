package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"bilibili-osu-downloader/internal/config"
)

func TestHistoryPersistenceAndReload(t *testing.T) {
	dir := t.TempDir()
	historyPath := filepath.Join(dir, "history.json")
	cfg := config.Config{HistoryFile: historyPath}

	srv := NewServer(cfg, Hooks{})
	srv.UpsertRequest(BeatmapRequestRecord{
		ID:           "req-1",
		Timestamp:    "2026-12-09T13:00:00+08:00",
		Username:     "playerA",
		Origin:       12345,
		Raw:          "osu 4274117",
		BeatmapID:    4274117,
		BeatmapsetID: 2041750,
		Artist:       "MORE MORE JUMP!",
		Title:        "Momoiro no Kagi",
		Mirror:       "Sayobot",
		Status:       ReqDownloaded,
	})
	srv.UpsertRequest(BeatmapRequestRecord{
		ID:        "req-2",
		Timestamp: "2026-12-09T13:01:00+08:00",
		Username:  "playerB",
		Origin:    12345,
		Raw:       "osu.ppy.sh/b/4274117",
		Status:    ReqDownloading,
	})

	// Simulate restart: new server loads persisted records.
	reloaded := NewServer(cfg, Hooks{})
	snap := reloaded.snapshot()
	if len(snap.Requests) != 2 {
		t.Fatalf("expected 2 reloaded records, got %d", len(snap.Requests))
	}
	if snap.Requests[0].ID != "req-2" || snap.Requests[0].Status != ReqFailed {
		t.Fatalf("expected interrupted downloading record to become failed, got %#v", snap.Requests[0])
	}
	if snap.Requests[1].ID != "req-1" || snap.Requests[1].Status != ReqDownloaded {
		t.Fatalf("expected downloaded record preserved, got %#v", snap.Requests[1])
	}

	reloaded.ClearHistory()
	afterClear := NewServer(cfg, Hooks{})
	if len(afterClear.snapshot().Requests) != 0 {
		t.Fatalf("expected empty history after clear, got %d", len(afterClear.snapshot().Requests))
	}
}

func TestOverlayRouteAndQueueControls(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{HistoryFile: filepath.Join(dir, "history.json")}
	srv := NewServer(cfg, Hooks{})
	srv.UpsertRequest(BeatmapRequestRecord{
		ID:           "req-1",
		Timestamp:    "2026-12-09T20:00:00+08:00",
		Username:     "观众甲",
		Raw:          "osu 4274117",
		BeatmapsetID: 2041750,
		Artist:       "Artist",
		Title:        "Song A",
		Status:       ReqDownloaded,
	})
	srv.UpsertRequest(BeatmapRequestRecord{
		ID:        "req-2",
		Timestamp: "2026-12-09T20:01:00+08:00",
		Username:  "观众乙",
		Raw:       "osu 123456",
		Status:    ReqQueued,
	})

	mux, err := srv.newMux()
	if err != nil {
		t.Fatalf("newMux failed: %v", err)
	}

	// /overlay should serve the SPA HTML with 200 OK.
	reqOverlay := httptest.NewRequest(http.MethodGet, "/overlay", nil)
	recOverlay := httptest.NewRecorder()
	mux.ServeHTTP(recOverlay, reqOverlay)
	if recOverlay.Code != http.StatusOK || !strings.Contains(recOverlay.Body.String(), `<div id="root">`) {
		t.Fatalf("unexpected /overlay response: code=%d body=%q", recOverlay.Code, recOverlay.Body.String())
	}

	// Toggle req-1 as played.
	reqToggle := httptest.NewRequest(http.MethodPost, "/api/queue/toggle", bytes.NewBufferString(`{"id":"req-1"}`))
	recToggle := httptest.NewRecorder()
	mux.ServeHTTP(recToggle, reqToggle)
	if recToggle.Code != http.StatusOK {
		t.Fatalf("toggle failed: code=%d body=%s", recToggle.Code, recToggle.Body.String())
	}
	var toggled BeatmapRequestRecord
	if err := json.Unmarshal(recToggle.Body.Bytes(), &toggled); err != nil || !toggled.Played {
		t.Fatalf("expected req-1 played=true, got err=%v rec=%#v", err, toggled)
	}

	// Clear remaining queue items; history remains preserved.
	reqClear := httptest.NewRequest(http.MethodPost, "/api/queue/clear", nil)
	recClear := httptest.NewRecorder()
	mux.ServeHTTP(recClear, reqClear)
	if recClear.Code != http.StatusNoContent {
		t.Fatalf("clear queue failed: code=%d", recClear.Code)
	}

	reloaded := NewServer(cfg, Hooks{})
	snap := reloaded.snapshot()
	if len(snap.Requests) != 2 {
		t.Fatalf("expected history records preserved after queue clear, got %d", len(snap.Requests))
	}
	for _, r := range snap.Requests {
		if !r.Played {
			t.Fatalf("expected all queue records marked played, got %#v", r)
		}
	}
}
