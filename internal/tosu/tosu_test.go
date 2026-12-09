package tosu

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchV1AndV2(t *testing.T) {
	srvV1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"menu": {
				"state": 2,
				"bm": {
					"id": 4274117,
					"set": 2041750,
					"metadata": {
						"artist": "MORE MORE JUMP!",
						"title": "Momoiro no Kagi",
						"difficulty": "Expert"
					}
				}
			}
		}`))
	}))
	defer srvV1.Close()

	client := NewClient()
	client.HTTPClient = srvV1.Client()

	st := client.Fetch(context.Background(), srvV1.URL)
	if !st.Connected || st.State != StatePlaying || st.BeatmapsetID != 2041750 || st.BeatmapID != 4274117 || st.Title != "Momoiro no Kagi" {
		t.Fatalf("unexpected v1 status: %#v", st)
	}

	srvV2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"state": {"number": 7, "name": "resultScreen"},
			"beatmap": {"id": 4274117, "set": 2041750, "artist": "Artist", "title": "Song", "version": "Insane"}
		}`))
	}))
	defer srvV2.Close()

	st2 := client.Fetch(context.Background(), srvV2.URL)
	if !st2.Connected || st2.State != StateResult || st2.BeatmapsetID != 2041750 || st2.Difficulty != "Insane" {
		t.Fatalf("unexpected v2 status: %#v", st2)
	}
}

func TestTrackerLifecycle(t *testing.T) {
	tr := NewTracker()
	tr.MinPlayDuration = 5 * time.Second
	t0 := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)

	queue := []QueueCandidate{
		{ID: "req-1", BeatmapsetID: 100, BeatmapID: 1001, Artist: "A", Title: "Song A"},
		{ID: "req-2", BeatmapsetID: 200, BeatmapID: 2001, Artist: "B", Title: "Song B"},
	}

	// 1. Hovering in Song Select should not mark as playing or completed.
	playing, completed := tr.Update(Status{Connected: true, State: StateSongSelect, BeatmapsetID: 100}, t0, queue)
	if playing != "" || len(completed) != 0 {
		t.Fatalf("expected idle on song select, got playing=%q completed=%v", playing, completed)
	}

	// 2. Start playing req-1 -> playing="req-1".
	playing, completed = tr.Update(Status{Connected: true, State: StatePlaying, BeatmapsetID: 100}, t0.Add(1*time.Second), queue)
	if playing != "req-1" || len(completed) != 0 {
		t.Fatalf("expected req-1 playing, got playing=%q completed=%v", playing, completed)
	}

	// 3. Exit to Song Select on the SAME song (e.g. changing mods) -> NOT completed.
	playing, completed = tr.Update(Status{Connected: true, State: StateSongSelect, BeatmapsetID: 100}, t0.Add(10*time.Second), queue)
	if playing != "" || len(completed) != 0 {
		t.Fatalf("expected mod-change on same map not to complete, got playing=%q completed=%v", playing, completed)
	}

	// 4. Resume playing req-1, then reach Result screen -> auto-completed!
	playing, completed = tr.Update(Status{Connected: true, State: StatePlaying, BeatmapsetID: 100}, t0.Add(12*time.Second), queue)
	if playing != "req-1" || len(completed) != 0 {
		t.Fatalf("expected req-1 playing again, got playing=%q completed=%v", playing, completed)
	}
	playing, completed = tr.Update(Status{Connected: true, State: StateResult, BeatmapsetID: 100}, t0.Add(60*time.Second), queue)
	if playing != "" || len(completed) != 1 || completed[0] != "req-1" {
		t.Fatalf("expected req-1 auto-completed on result screen, got playing=%q completed=%v", playing, completed)
	}

	// 5. Play req-2 for >5s, then quit to Song Select and switch to a different map -> auto-completed!
	queue = queue[1:]
	playing, completed = tr.Update(Status{Connected: true, State: StatePlaying, BeatmapsetID: 200}, t0.Add(70*time.Second), queue)
	if playing != "req-2" || len(completed) != 0 {
		t.Fatalf("expected req-2 playing, got playing=%q completed=%v", playing, completed)
	}
	playing, completed = tr.Update(Status{Connected: true, State: StateSongSelect, BeatmapsetID: 999}, t0.Add(80*time.Second), queue)
	if playing != "" || len(completed) != 1 || completed[0] != "req-2" {
		t.Fatalf("expected req-2 completed after switching to another song, got playing=%q completed=%v", playing, completed)
	}
}
