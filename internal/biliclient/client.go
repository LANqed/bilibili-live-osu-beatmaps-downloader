package biliclient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/132.0.0.0 Safari/537.36"

	defaultRoomInitURL  = "https://api.live.bilibili.com/room/v1/Room/room_init"
	defaultNavURL       = "https://api.bilibili.com/x/web-interface/nav"
	defaultSpiURL       = "https://api.bilibili.com/x/frontend/finger/spi"
	defaultDanmuInfoURL = "https://api.live.bilibili.com/xlive/web-room/v1/index/getDanmuInfo"
	defaultFallbackHost = "broadcastlv.chat.bilibili.com"
)

type IncomingEvent struct {
	Type     string
	Origin   int64
	Username string
	Message  string
	SendType int
}

type StatusInfo struct {
	Status     string
	RealRoomID int64
	Detail     string
}

type EventHandler func(ev IncomingEvent)
type StatusHandler func(info StatusInfo)

type danmuHost struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	WSSPort int    `json:"wss_port"`
	WSPort  int    `json:"ws_port"`
}

type Client struct {
	mu        sync.RWMutex
	roomID    int64
	cookie    string
	reconnect chan struct{}

	// Customizable endpoints & timers for unit tests.
	HTTPClient        *http.Client
	RoomInitURL       string
	NavURL            string
	SpiURL            string
	DanmuInfoURL      string
	HeartbeatInterval time.Duration
	ReadTimeout       time.Duration
}

func New(roomID int64, cookie string) *Client {
	return &Client{
		roomID:            roomID,
		cookie:            NormalizeCookie(cookie),
		reconnect:         make(chan struct{}, 1),
		HTTPClient:        &http.Client{Timeout: 15 * time.Second},
		RoomInitURL:       defaultRoomInitURL,
		NavURL:            defaultNavURL,
		SpiURL:            defaultSpiURL,
		DanmuInfoURL:      defaultDanmuInfoURL,
		HeartbeatInterval: 30 * time.Second,
		ReadTimeout:       75 * time.Second,
	}
}

func (c *Client) UpdateTarget(roomID int64, cookie string) {
	c.mu.Lock()
	c.roomID = roomID
	c.cookie = NormalizeCookie(cookie)
	c.mu.Unlock()
	c.TriggerReconnect()
}

func (c *Client) TriggerReconnect() {
	select {
	case c.reconnect <- struct{}{}:
	default:
	}
}

func (c *Client) getTarget() (int64, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.roomID, c.cookie
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// Run connects directly to the Bilibili live danmaku WebSocket server and dispatches
// DANMU_MSG / SUPER_CHAT_MESSAGE events until ctx is cancelled.
func (c *Client) Run(ctx context.Context, handler EventHandler, onStatus StatusHandler) {
	backoff := 3 * time.Second
	const maxBackoff = 60 * time.Second
	attempt := 0

	emitStatus := func(status string, realRoomID int64, detail string) {
		if onStatus != nil {
			onStatus(StatusInfo{
				Status:     status,
				RealRoomID: realRoomID,
				Detail:     detail,
			})
		}
	}

	for {
		if ctx.Err() != nil {
			emitStatus("disconnected", 0, "")
			return
		}

		roomID, cookie := c.getTarget()
		if roomID <= 0 {
			emitStatus("disconnected", 0, "未配置直播间房间号，请在右上角设置中填写 ROOM_ID")
			select {
			case <-ctx.Done():
				return
			case <-c.reconnect:
				backoff = 3 * time.Second
				attempt = 0
				continue
			}
		}

		if attempt == 0 {
			emitStatus("connecting", 0, fmt.Sprintf("正在连接直播间 %d...", roomID))
		} else {
			emitStatus("reconnecting", 0, fmt.Sprintf("正在重连直播间 %d...", roomID))
		}

		connCtx, cancelConn := context.WithCancel(ctx)
		go func() {
			select {
			case <-c.reconnect:
				cancelConn()
			case <-connCtx.Done():
			}
		}()

		connectedAt := time.Now()
		err := c.connectAndRead(connCtx, roomID, cookie, handler, emitStatus)
		cancelConn()

		if ctx.Err() != nil {
			emitStatus("disconnected", 0, "")
			return
		}

		// If target was updated/reconnected immediately, skip backoff delay.
		select {
		case <-c.reconnect:
			backoff = 3 * time.Second
			attempt = 0
			continue
		default:
		}

		if time.Since(connectedAt) > 10*time.Second {
			backoff = 3 * time.Second
			attempt = 0
		} else {
			attempt++
		}

		errMsg := ""
		if err != nil {
			errMsg = err.Error()
			log.Printf("[bili] Disconnected from room %d (%v), reconnecting in %s...", roomID, err, backoff)
		} else {
			log.Printf("[bili] Disconnected from room %d, reconnecting in %s...", roomID, backoff)
		}

		emitStatus("reconnecting", 0, fmt.Sprintf("连接中断（%s），%s 后重试", errMsg, backoff))

		select {
		case <-ctx.Done():
			emitStatus("disconnected", 0, "")
			return
		case <-c.reconnect:
			backoff = 3 * time.Second
			attempt = 0
		case <-time.After(backoff):
			backoff = time.Duration(float64(backoff) * 1.5)
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func (c *Client) connectAndRead(
	ctx context.Context,
	roomID int64,
	cookie string,
	handler EventHandler,
	emitStatus func(status string, realRoomID int64, detail string),
) error {
	realRoomID, err := c.resolveRealRoomID(ctx, roomID, cookie)
	if err != nil {
		return fmt.Errorf("解析真实房间号失败: %w", err)
	}

	buvid3 := ExtractCookieValue(cookie, "buvid3")
	if buvid3 == "" {
		if fetched, err := c.fetchBuvid3(ctx, cookie); err == nil && fetched != "" {
			buvid3 = fetched
		} else {
			buvid3 = generateFallbackBuvid()
		}
		if cookie == "" {
			cookie = "buvid3=" + buvid3
		} else {
			cookie = cookie + "; buvid3=" + buvid3
		}
	}

	uid := parseInt64(ExtractCookieValue(cookie, "DedeUserID"))
	imgKey, subKey, navUID, navErr := c.fetchNavInfo(ctx, cookie)
	if navErr != nil {
		log.Printf("[bili] Warning: failed to fetch WBI keys (%v), trying getDanmuInfo without WBI", navErr)
	}
	if uid == 0 && navUID > 0 {
		uid = navUID
	}

	token, hosts, err := c.fetchDanmuInfo(ctx, realRoomID, cookie, imgKey, subKey)
	if err != nil {
		return fmt.Errorf("获取弹幕服务器配置失败: %w", err)
	}
	if len(hosts) == 0 {
		hosts = []danmuHost{{Host: defaultFallbackHost, WSSPort: 443}}
	}

	var conn *websocket.Conn
	var dialErr error
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	headers := http.Header{
		"User-Agent": []string{defaultUserAgent},
		"Origin":     []string{"https://live.bilibili.com"},
	}

	for _, h := range hosts {
		wsURL := buildWSURL(h)
		conn, _, dialErr = dialer.DialContext(ctx, wsURL, headers)
		if dialErr == nil {
			break
		}
	}
	if conn == nil {
		return fmt.Errorf("连接弹幕 WebSocket 失败: %w", dialErr)
	}
	defer conn.Close()

	var writeMu sync.Mutex
	writeBinary := func(data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteMessage(websocket.BinaryMessage, data)
	}

	authPayload := struct {
		UID      int64  `json:"uid"`
		RoomID   int64  `json:"roomid"`
		ProtoVer int    `json:"protover"`
		Platform string `json:"platform"`
		Type     int    `json:"type"`
		Key      string `json:"key"`
		Buvid    string `json:"buvid,omitempty"`
	}{
		UID:      uid,
		RoomID:   realRoomID,
		ProtoVer: int(ProtoBrotli),
		Platform: "web",
		Type:     2,
		Key:      token,
		Buvid:    buvid3,
	}
	authBody, err := json.Marshal(authPayload)
	if err != nil {
		return err
	}
	if err := writeBinary(EncodePacket(ProtoInt, OpAuth, 1, authBody)); err != nil {
		return fmt.Errorf("发送认证包失败: %w", err)
	}

	// Wait for OpAuthReply before starting heartbeat loop.
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, firstFrame, err := conn.ReadMessage()
	if err != nil {
		return fmt.Errorf("读取认证响应失败: %w", err)
	}
	firstPackets, err := DecodePackets(firstFrame)
	if err != nil {
		return fmt.Errorf("解析认证响应失败: %w", err)
	}
	authed := false
	for _, pkt := range firstPackets {
		if pkt.Operation == OpAuthReply {
			var reply struct {
				Code int `json:"code"`
			}
			if err := json.Unmarshal(pkt.Body, &reply); err == nil && reply.Code != 0 {
				return fmt.Errorf("直播间认证被拒绝 (code=%d)", reply.Code)
			}
			authed = true
		}
	}
	if !authed {
		return errors.New("未收到直播间认证响应")
	}

	modeLabel := "游客模式"
	if uid > 0 {
		modeLabel = fmt.Sprintf("已登录 UID %d", uid)
	}
	log.Printf("[bili] Connected to room %d (input=%d, %s)", realRoomID, roomID, modeLabel)
	emitStatus("connected", realRoomID, fmt.Sprintf("直播间 %d（%s）", realRoomID, modeLabel))

	// Send initial heartbeat immediately.
	if err := writeBinary(EncodePacket(ProtoInt, OpHeartbeat, 1, []byte("[object Object]"))); err != nil {
		return fmt.Errorf("发送初始心跳失败: %w", err)
	}

	done := make(chan struct{})
	defer close(done)

	// Close connection promptly on context cancellation.
	go func() {
		select {
		case <-ctx.Done():
			writeMu.Lock()
			_ = conn.WriteControl(
				websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""),
				time.Now().Add(2*time.Second),
			)
			writeMu.Unlock()
			_ = conn.Close()
		case <-done:
		}
	}()

	// Periodic heartbeat goroutine.
	hbInterval := c.HeartbeatInterval
	if hbInterval <= 0 {
		hbInterval = 30 * time.Second
	}
	go func() {
		ticker := time.NewTicker(hbInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := writeBinary(EncodePacket(ProtoInt, OpHeartbeat, 1, []byte("[object Object]"))); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	readTimeout := c.ReadTimeout
	if readTimeout <= 0 {
		readTimeout = 75 * time.Second
	}

	for {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return err
		}

		packets, err := DecodePackets(payload)
		if err != nil {
			log.Printf("[bili] Packet decode warning: %v", err)
		}
		for _, pkt := range packets {
			if pkt.Operation != OpMessage {
				continue
			}
			if ev, ok := ParseCommand(realRoomID, pkt.Body); ok && handler != nil {
				handler(ev)
			}
		}
	}
}

func buildWSURL(h danmuHost) string {
	host := strings.TrimSpace(h.Host)
	if host == "" {
		host = defaultFallbackHost
	}
	// Allow full ws:// or wss:// URLs directly in unit tests.
	if strings.HasPrefix(host, "ws://") || strings.HasPrefix(host, "wss://") {
		return host
	}
	port := h.WSSPort
	if port <= 0 {
		port = 443
	}
	return fmt.Sprintf("wss://%s:%d/sub", host, port)
}

func (c *Client) doGetJSON(ctx context.Context, targetURL, referer, cookie string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) resolveRealRoomID(ctx context.Context, roomID int64, cookie string) (int64, error) {
	base := c.RoomInitURL
	if base == "" {
		base = defaultRoomInitURL
	}
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			RoomID int64 `json:"room_id"`
		} `json:"data"`
	}
	target := fmt.Sprintf("%s?id=%d", base, roomID)
	if err := c.doGetJSON(ctx, target, fmt.Sprintf("https://live.bilibili.com/%d", roomID), cookie, &resp); err != nil {
		return 0, err
	}
	if resp.Code != 0 {
		return 0, fmt.Errorf("API code=%d (%s)", resp.Code, resp.Message)
	}
	if resp.Data.RoomID <= 0 {
		return 0, fmt.Errorf("无效的直播间号: %d", roomID)
	}
	return resp.Data.RoomID, nil
}

func (c *Client) fetchBuvid3(ctx context.Context, cookie string) (string, error) {
	base := c.SpiURL
	if base == "" {
		base = defaultSpiURL
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			B3 string `json:"b_3"`
		} `json:"data"`
	}
	if err := c.doGetJSON(ctx, base, "https://www.bilibili.com/", cookie, &resp); err != nil {
		return "", err
	}
	if resp.Code != 0 || strings.TrimSpace(resp.Data.B3) == "" {
		return "", errors.New("empty buvid3")
	}
	return strings.TrimSpace(resp.Data.B3), nil
}

func (c *Client) fetchNavInfo(ctx context.Context, cookie string) (imgKey, subKey string, uid int64, err error) {
	base := c.NavURL
	if base == "" {
		base = defaultNavURL
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			IsLogin bool  `json:"isLogin"`
			Mid     int64 `json:"mid"`
			WbiImg  struct {
				ImgURL string `json:"img_url"`
				SubURL string `json:"sub_url"`
			} `json:"wbi_img"`
		} `json:"data"`
	}
	if err := c.doGetJSON(ctx, base, "https://www.bilibili.com/", cookie, &resp); err != nil {
		return "", "", 0, err
	}
	imgKey = extractWBIKey(resp.Data.WbiImg.ImgURL)
	subKey = extractWBIKey(resp.Data.WbiImg.SubURL)
	if resp.Data.IsLogin && resp.Data.Mid > 0 {
		uid = resp.Data.Mid
	}
	if imgKey == "" || subKey == "" {
		return "", "", uid, errors.New("missing wbi_img keys in nav response")
	}
	return imgKey, subKey, uid, nil
}

func (c *Client) fetchDanmuInfo(ctx context.Context, realRoomID int64, cookie, imgKey, subKey string) (string, []danmuHost, error) {
	base := c.DanmuInfoURL
	if base == "" {
		base = defaultDanmuInfoURL
	}
	params := map[string]string{
		"id":           strconv.FormatInt(realRoomID, 10),
		"type":         "0",
		"web_location": "444.8",
	}
	var query string
	if imgKey != "" && subKey != "" {
		query = SignWBI(params, imgKey, subKey, time.Now())
	} else {
		query = fmt.Sprintf("id=%d&type=0&web_location=444.8", realRoomID)
	}

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Token    string      `json:"token"`
			HostList []danmuHost `json:"host_list"`
		} `json:"data"`
	}
	target := base + "?" + query
	if err := c.doGetJSON(ctx, target, fmt.Sprintf("https://live.bilibili.com/%d", realRoomID), cookie, &resp); err != nil {
		return "", nil, err
	}
	if resp.Code != 0 {
		return "", nil, fmt.Errorf("API code=%d (%s)", resp.Code, resp.Message)
	}
	return resp.Data.Token, resp.Data.HostList, nil
}

func parseInt64(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func generateFallbackBuvid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	h := strings.ToUpper(hex.EncodeToString(b[:]))
	return fmt.Sprintf("%s-%s-%s-%s-%s00000infoc", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}
