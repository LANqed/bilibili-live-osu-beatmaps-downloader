package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	RoomID          int64
	BiliCookie      string
	DownloadDir     string
	OsuSongsDir     string
	TosuURL         string
	HistoryFile     string
	AutoOpen        bool
	NoVideo         bool
	Cooldown        time.Duration
	ListenSuperchat bool
	WebPort         int
	OpenWebUI       bool
}

type DTO struct {
	RoomID          int64  `json:"roomId"`
	BiliCookie      string `json:"biliCookie"`
	DownloadDir     string `json:"downloadDir"`
	OsuSongsDir     string `json:"osuSongsDir"`
	TosuURL         string `json:"tosuUrl"`
	HistoryFile     string `json:"historyFile"`
	AutoOpen        bool   `json:"autoOpen"`
	NoVideo         bool   `json:"noVideo"`
	CooldownMs      int64  `json:"cooldownMs"`
	ListenSuperchat bool   `json:"listenSuperchat"`
	WebPort         int    `json:"webPort"`
	OpenWebUI       bool   `json:"openWebUi"`
}

func (c Config) ToDTO() DTO {
	return DTO{
		RoomID:          c.RoomID,
		BiliCookie:      c.BiliCookie,
		DownloadDir:     c.DownloadDir,
		OsuSongsDir:     c.OsuSongsDir,
		TosuURL:         c.TosuURL,
		HistoryFile:     c.HistoryFile,
		AutoOpen:        c.AutoOpen,
		NoVideo:         c.NoVideo,
		CooldownMs:      c.Cooldown.Milliseconds(),
		ListenSuperchat: c.ListenSuperchat,
		WebPort:         c.WebPort,
		OpenWebUI:       c.OpenWebUI,
	}
}

func FromDTO(d DTO, current Config) Config {
	downloadDir := strings.TrimSpace(d.DownloadDir)
	if downloadDir == "" {
		downloadDir = current.DownloadDir
	} else if abs, err := filepath.Abs(downloadDir); err == nil {
		downloadDir = abs
	}
	osuSongsDir := strings.TrimSpace(d.OsuSongsDir)
	if osuSongsDir != "" {
		if abs, err := filepath.Abs(osuSongsDir); err == nil {
			osuSongsDir = abs
		}
	}
	historyFile := strings.TrimSpace(d.HistoryFile)
	if historyFile == "" {
		historyFile = current.HistoryFile
	} else if abs, err := filepath.Abs(historyFile); err == nil {
		historyFile = abs
	}
	cooldownMs := d.CooldownMs
	if cooldownMs <= 0 {
		cooldownMs = 10000
	}
	webPort := d.WebPort
	if webPort <= 0 || webPort > 65535 {
		webPort = current.WebPort
	}
	return Config{
		RoomID:          max(0, d.RoomID),
		BiliCookie:      strings.TrimSpace(d.BiliCookie),
		DownloadDir:     downloadDir,
		OsuSongsDir:     osuSongsDir,
		TosuURL:         strings.TrimSpace(d.TosuURL),
		HistoryFile:     historyFile,
		AutoOpen:        d.AutoOpen,
		NoVideo:         d.NoVideo,
		Cooldown:        time.Duration(cooldownMs) * time.Millisecond,
		ListenSuperchat: d.ListenSuperchat,
		WebPort:         webPort,
		OpenWebUI:       d.OpenWebUI,
	}
}

func Load() Config {
	loadDotEnv(".env")

	downloadDir := strings.TrimSpace(os.Getenv("DOWNLOAD_DIR"))
	if downloadDir == "" {
		downloadDir = "./downloads"
	}
	if abs, err := filepath.Abs(downloadDir); err == nil {
		downloadDir = abs
	}

	osuSongsDir := strings.TrimSpace(os.Getenv("OSU_SONGS_DIR"))
	if osuSongsDir != "" {
		if abs, err := filepath.Abs(osuSongsDir); err == nil {
			osuSongsDir = abs
		}
	}

	historyFile := strings.TrimSpace(os.Getenv("HISTORY_FILE"))
	if historyFile == "" {
		historyFile = "./history.json"
	}
	if abs, err := filepath.Abs(historyFile); err == nil {
		historyFile = abs
	}

	tosuURL, tosuSet := os.LookupEnv("TOSU_URL")
	if !tosuSet {
		tosuURL = "http://127.0.0.1:24050/json"
	} else {
		tosuURL = strings.TrimSpace(tosuURL)
	}

	cooldownMs := parsePositiveInt64(os.Getenv("COOLDOWN_MS"), 10000)
	webPort := int(parsePositiveInt64(os.Getenv("WEB_PORT"), 9697))
	if webPort <= 0 || webPort > 65535 {
		webPort = 9697
	}

	return Config{
		RoomID:          parsePositiveInt64(os.Getenv("ROOM_ID"), 0),
		BiliCookie:      strings.TrimSpace(os.Getenv("BILI_COOKIE")),
		DownloadDir:     downloadDir,
		OsuSongsDir:     osuSongsDir,
		TosuURL:         tosuURL,
		HistoryFile:     historyFile,
		AutoOpen:        parseBool(os.Getenv("AUTO_OPEN"), true),
		NoVideo:         parseBool(os.Getenv("NO_VIDEO"), false),
		Cooldown:        time.Duration(cooldownMs) * time.Millisecond,
		ListenSuperchat: parseBool(os.Getenv("LISTEN_SUPERCHAT"), true),
		WebPort:         webPort,
		OpenWebUI:       parseBool(os.Getenv("OPEN_WEB_UI"), true),
	}
}

func SaveDotEnv(path string, c Config) error {
	lines := []string{
		fmt.Sprintf("ROOM_ID=%d", c.RoomID),
		fmt.Sprintf("BILI_COOKIE=%s", c.BiliCookie),
		fmt.Sprintf("DOWNLOAD_DIR=%s", c.DownloadDir),
		fmt.Sprintf("OSU_SONGS_DIR=%s", c.OsuSongsDir),
		fmt.Sprintf("TOSU_URL=%s", c.TosuURL),
		fmt.Sprintf("HISTORY_FILE=%s", c.HistoryFile),
		fmt.Sprintf("AUTO_OPEN=%t", c.AutoOpen),
		fmt.Sprintf("NO_VIDEO=%t", c.NoVideo),
		fmt.Sprintf("COOLDOWN_MS=%d", c.Cooldown.Milliseconds()),
		fmt.Sprintf("LISTEN_SUPERCHAT=%t", c.ListenSuperchat),
		fmt.Sprintf("WEB_PORT=%d", c.WebPort),
		fmt.Sprintf("OPEN_WEB_UI=%t", c.OpenWebUI),
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		val = strings.Trim(val, `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func parseBool(v string, def bool) bool {
	s := strings.TrimSpace(strings.ToLower(v))
	if s == "" {
		return def
	}
	switch s {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func parsePositiveInt64(v string, def int64) int64 {
	s := strings.TrimSpace(v)
	if s == "" {
		return def
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return def
	}
	return n
}
