package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"bilibili-osu-downloader/internal/biliclient"
	"bilibili-osu-downloader/internal/config"
	"bilibili-osu-downloader/internal/downloader"
	"bilibili-osu-downloader/internal/osudetect"
	"bilibili-osu-downloader/internal/parser"
	"bilibili-osu-downloader/internal/tosu"
	"bilibili-osu-downloader/internal/updater"
	"bilibili-osu-downloader/internal/version"
	"bilibili-osu-downloader/internal/webui"
)

type requestItem struct {
	id        string
	timestamp string
	username  string
	origin    int64
	ref       parser.BeatmapRef
}

type coordinator struct {
	mu        sync.RWMutex
	cfg       config.Config
	dl        *downloader.Downloader
	ui        *webui.Server
	queue     chan requestItem
	cooldowns map[int64]time.Time
	inFlight  map[int64]bool
	seq       atomic.Int64
}

func newCoordinator(cfg config.Config, dl *downloader.Downloader, ui *webui.Server) *coordinator {
	return &coordinator{
		cfg:       cfg,
		dl:        dl,
		ui:        ui,
		queue:     make(chan requestItem, 128),
		cooldowns: make(map[int64]time.Time),
		inFlight:  make(map[int64]bool),
	}
}

func (c *coordinator) updateConfig(cfg config.Config) {
	c.mu.Lock()
	c.cfg = cfg
	c.mu.Unlock()
}

func (c *coordinator) getConfig() config.Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func (c *coordinator) enqueue(username string, origin int64, text string) {
	refs := parser.ParseBeatmapRefs(text)
	for _, ref := range refs {
		id := fmt.Sprintf("req-%d-%d", time.Now().UnixMilli(), c.seq.Add(1))
		ts := time.Now().Format(time.RFC3339)
		item := requestItem{
			id:        id,
			timestamp: ts,
			username:  username,
			origin:    origin,
			ref:       ref,
		}

		c.ui.UpsertRequest(webui.BeatmapRequestRecord{
			ID:           id,
			Timestamp:    ts,
			Username:     username,
			Origin:       origin,
			Raw:          ref.Raw,
			BeatmapID:    ref.BeatmapID,
			BeatmapsetID: ref.BeatmapsetID,
			Status:       webui.ReqQueued,
		})

		select {
		case c.queue <- item:
		default:
			log.Printf("[osu] Request queue full, dropping %q from %s", ref.Raw, username)
			c.ui.UpsertRequest(webui.BeatmapRequestRecord{
				ID:           id,
				Timestamp:    ts,
				Username:     username,
				Origin:       origin,
				Raw:          ref.Raw,
				BeatmapID:    ref.BeatmapID,
				BeatmapsetID: ref.BeatmapsetID,
				Status:       webui.ReqFailed,
				Error:        "request queue full",
			})
		}
	}
}

func (c *coordinator) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case item := <-c.queue:
			c.handleItem(ctx, item)
		}
	}
}

func (c *coordinator) handleItem(ctx context.Context, item requestItem) {
	cfg := c.getConfig()

	rec := webui.BeatmapRequestRecord{
		ID:           item.id,
		Timestamp:    item.timestamp,
		Username:     item.username,
		Origin:       item.origin,
		Raw:          item.ref.Raw,
		BeatmapID:    item.ref.BeatmapID,
		BeatmapsetID: item.ref.BeatmapsetID,
		Status:       webui.ReqResolving,
	}
	c.ui.UpsertRequest(rec)

	info, err := c.dl.ResolveBeatmapset(ctx, item.ref)
	if err != nil {
		log.Printf("[osu] Could not resolve beatmapset for %q (from %s @ room %d): %v",
			item.ref.Raw, item.username, item.origin, err)
		rec.Status = webui.ReqFailed
		rec.Error = err.Error()
		c.ui.UpsertRequest(rec)
		return
	}

	rec.BeatmapsetID = info.BeatmapsetID
	rec.Artist = info.Artist
	rec.Title = info.Title

	c.mu.Lock()
	if last, ok := c.cooldowns[info.BeatmapsetID]; ok && time.Since(last) < cfg.Cooldown {
		c.mu.Unlock()
		log.Printf("[osu] Skipping beatmapset %d (cooldown active, requested by %s)",
			info.BeatmapsetID, item.username)
		rec.Status = webui.ReqCooldown
		c.ui.UpsertRequest(rec)
		return
	}
	if c.inFlight[info.BeatmapsetID] {
		c.mu.Unlock()
		rec.Status = webui.ReqCooldown
		c.ui.UpsertRequest(rec)
		return
	}
	c.inFlight[info.BeatmapsetID] = true
	c.cooldowns[info.BeatmapsetID] = time.Now()
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inFlight, info.BeatmapsetID)
		c.mu.Unlock()
	}()

	rec.Status = webui.ReqDownloading
	c.ui.UpsertRequest(rec)

	label := ""
	if info.Artist != "" && info.Title != "" {
		label = " (" + info.Artist + " - " + info.Title + ")"
	}
	log.Printf("[osu] Processing request from %s (room %d): %d%s",
		item.username, item.origin, info.BeatmapsetID, label)

	osuStatus := osudetect.Detect(cfg.OsuSongsDir)
	c.ui.SetOsuStatus(osuStatus)

	targetDir := cfg.DownloadDir
	autoOpen := cfg.AutoOpen
	osuExePath := ""
	if !osuStatus.Running {
		autoOpen = false
		if osuStatus.StableSongsDir != "" {
			targetDir = osuStatus.StableSongsDir
			log.Printf("[osu] osu! not running; placing beatmapset %d into Songs folder: %s",
				info.BeatmapsetID, targetDir)
		} else {
			log.Printf("[osu] osu! not running; saving beatmapset %d to %s without launching",
				info.BeatmapsetID, targetDir)
		}
	} else if filepath.IsAbs(osuStatus.ExePath) {
		osuExePath = osuStatus.ExePath
		if autoOpen {
			log.Printf("[osu] Detected running osu! (%s); will import directly via %s",
				osuStatus.Version, osuExePath)
		}
	} else {
		autoOpen = false
		log.Printf("[osu] osu! running but executable path unavailable; saving to %s without system default open",
			targetDir)
	}

	res, err := c.dl.DownloadBeatmapset(ctx, *info, downloader.Options{
		DownloadDir: targetDir,
		TempDir:     "./downloads",
		NoVideo:     cfg.NoVideo,
		AutoOpen:    autoOpen,
		OsuExePath:  osuExePath,
	})
	if err != nil {
		log.Printf("[osu] Failed to download beatmapset %d: %v", info.BeatmapsetID, err)
		rec.Status = webui.ReqFailed
		rec.Error = err.Error()
		c.ui.UpsertRequest(rec)
		return
	}

	rec.FilePath = res.FilePath
	rec.Mirror = res.Mirror
	if res.Status == downloader.StatusAlreadyExists {
		rec.Status = webui.ReqAlreadyExists
		log.Printf("[osu] Already exists: %s", res.FilePath)
	} else {
		rec.Status = webui.ReqDownloaded
		log.Printf("[osu] Downloaded via %s: %s", res.Mirror, res.FilePath)
	}
	c.ui.UpsertRequest(rec)
}

func main() {
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("[config] Version: %s | Room: %d | Cookie set: %v | Tosu: %s | Download dir: %s | autoOpen=%v | noVideo=%v | webPort=%d",
		version.Version, cfg.RoomID, cfg.BiliCookie != "", cfg.TosuURL, cfg.DownloadDir, cfg.AutoOpen, cfg.NoVideo, cfg.WebPort)

	client := biliclient.New(cfg.RoomID, cfg.BiliCookie)
	updateChecker := updater.NewChecker(version.Version, version.Commit)
	var updateMu sync.Mutex

	var coord *coordinator
	var ui *webui.Server

	checkUpdate := func() updater.Info {
		updateMu.Lock()
		defer updateMu.Unlock()

		checking := updateChecker.BaseInfo()
		checking.Checking = true
		ui.SetUpdateInfo(checking)

		info := updateChecker.Check(ctx)
		ui.SetUpdateInfo(info)
		if info.HasUpdate {
			log.Printf("[updater] New release available: %s (current: %s) -> %s",
				info.LatestVersion, info.CurrentVersion, info.ReleaseURL)
		}
		return info
	}

	ui = webui.NewServer(cfg, webui.Hooks{
		OnConfigUpdate: func(newCfg config.Config) {
			prev := coord.getConfig()
			coord.updateConfig(newCfg)
			ui.SetOsuStatus(osudetect.Detect(newCfg.OsuSongsDir))

			if newCfg.RoomID != prev.RoomID || newCfg.BiliCookie != prev.BiliCookie {
				client.UpdateTarget(newCfg.RoomID, newCfg.BiliCookie)
			}
		},
		OnTestRequest: func(message string) {
			coord.enqueue("WebUI 测试", 0, message)
		},
		OnReconnect: func() {
			client.TriggerReconnect()
		},
		OnCheckUpdate: checkUpdate,
	})

	coord = newCoordinator(cfg, downloader.New(), ui)
	ui.SetOsuStatus(osudetect.Detect(cfg.OsuSongsDir))
	ui.SetUpdateInfo(updateChecker.BaseInfo())
	go coord.worker(ctx)

	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Second):
			checkUpdate()
		}
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkUpdate()
			}
		}
	}()

	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ui.SetOsuStatus(osudetect.Detect(coord.getConfig().OsuSongsDir))
			}
		}
	}()

	go func() {
		tosuClient := tosu.NewClient()
		tracker := tosu.NewTracker()
		poll := func() {
			tosuURL := coord.getConfig().TosuURL
			status := tosuClient.Fetch(ctx, tosuURL)
			playingID, completedIDs := tracker.Update(status, time.Now(), ui.QueueCandidates())
			if len(completedIDs) > 0 {
				played := true
				for _, id := range completedIDs {
					if rec, ok := ui.SetRequestPlayed(id, &played); ok {
						log.Printf("[tosu] Auto-marked beatmapset %d (%s) as played", rec.BeatmapsetID, rec.Username)
					}
				}
			}
			ui.SetTosuState(status, playingID)
		}

		poll()
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				poll()
			}
		}
	}()

	go func() {
		if err := ui.Start(ctx, cfg.WebPort); err != nil {
			log.Printf("[webui] Server error: %v", err)
		}
	}()

	if cfg.OpenWebUI {
		go func() {
			time.Sleep(400 * time.Millisecond)
			_ = downloader.DefaultOpenFile(fmt.Sprintf("http://127.0.0.1:%d", cfg.WebPort))
		}()
	}

	client.Run(
		ctx,
		func(ev biliclient.IncomingEvent) {
			activeCfg := coord.getConfig()
			switch ev.Type {
			case "message":
				if ev.SendType != 0 {
					return
				}
				coord.enqueue(ev.Username, ev.Origin, ev.Message)
			case "superchat":
				if !activeCfg.ListenSuperchat {
					return
				}
				coord.enqueue(ev.Username, ev.Origin, ev.Message)
			}
		},
		func(st biliclient.StatusInfo) {
			ui.SetLiveStatus(st.Status, st.RealRoomID, st.Detail)
		},
	)

	log.Println("[main] Shutdown complete")
}
