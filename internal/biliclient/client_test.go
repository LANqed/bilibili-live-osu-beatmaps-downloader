package biliclient

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/gorilla/websocket"
)

func TestWBISignature(t *testing.T) {
	imgKey := extractWBIKey("https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png")
	subKey := extractWBIKey("https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png")
	if imgKey != "7cd084941338484aae1ad9425b84077c" || subKey != "4932caff0ff746eab6f01bf08b70ac45" {
		t.Fatalf("unexpected extracted keys: img=%q sub=%q", imgKey, subKey)
	}

	mixin := GetMixinKey(imgKey, subKey)
	if len(mixin) != 32 {
		t.Fatalf("expected 32-char mixin key, got len=%d (%q)", len(mixin), mixin)
	}
	if mixin != "ea1db124af3c7062474693fa704f4ff8" {
		t.Fatalf("unexpected mixin key: got %q", mixin)
	}

	query := SignWBI(map[string]string{
		"id":           "21452505",
		"type":         "0",
		"web_location": "444.8",
	}, imgKey, subKey, time.Unix(1702204169, 0))

	if !strings.Contains(query, "id=21452505&type=0&web_location=444.8&wts=1702204169&w_rid=") {
		t.Fatalf("unexpected signed query: %s", query)
	}
}

func TestCookieHelpers(t *testing.T) {
	if got := NormalizeCookie("abc123%2C456"); got != "SESSDATA=abc123%2C456" {
		t.Fatalf("unexpected bare SESSDATA normalization: %q", got)
	}
	full := NormalizeCookie("Cookie: buvid3=TEST-BUVID; SESSDATA=foo; DedeUserID=98765\n")
	if got := ExtractCookieValue(full, "buvid3"); got != "TEST-BUVID" {
		t.Fatalf("got buvid3=%q, want TEST-BUVID", got)
	}
	if got := ExtractCookieValue(full, "DedeUserID"); got != "98765" {
		t.Fatalf("got DedeUserID=%q, want 98765", got)
	}
}

func TestEncodeDecodeZlibAndBrotli(t *testing.T) {
	msg1 := []byte(`{"cmd":"DANMU_MSG","info":[[0,1,25,16777215,1,2,0,"",0,0],"osu 4274117",[1,"alice"]]}`)
	msg2 := []byte(`{"cmd":"SUPER_CHAT_MESSAGE","data":{"message":"osu.ppy.sh/s/2041750","user_info":{"uname":"bob"}}}`)

	combined := append(
		EncodePacket(ProtoJSON, OpMessage, 1, msg1),
		EncodePacket(ProtoJSON, OpMessage, 1, msg2)...,
	)

	// Zlib compressed outer frame
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(combined); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zlibFrame := EncodePacket(ProtoZlib, OpMessage, 1, zbuf.Bytes())

	pkts, err := DecodePackets(zlibFrame)
	if err != nil {
		t.Fatalf("DecodePackets(zlib) error: %v", err)
	}
	if len(pkts) != 2 || string(pkts[0].Body) != string(msg1) || string(pkts[1].Body) != string(msg2) {
		t.Fatalf("unexpected zlib decoded packets: %#v", pkts)
	}

	// Brotli compressed outer frame
	var bbuf bytes.Buffer
	bw := brotli.NewWriter(&bbuf)
	if _, err := bw.Write(combined); err != nil {
		t.Fatal(err)
	}
	if err := bw.Close(); err != nil {
		t.Fatal(err)
	}
	brotliFrame := EncodePacket(ProtoBrotli, OpMessage, 1, bbuf.Bytes())

	pkts, err = DecodePackets(brotliFrame)
	if err != nil {
		t.Fatalf("DecodePackets(brotli) error: %v", err)
	}
	if len(pkts) != 2 || string(pkts[0].Body) != string(msg1) || string(pkts[1].Body) != string(msg2) {
		t.Fatalf("unexpected brotli decoded packets: %#v", pkts)
	}
}

func TestParseCommand(t *testing.T) {
	danmu := []byte(`{"cmd":"DANMU_MSG:4:0:2:2:2:0","info":[[0,1,25,16777215,1,2,0,"",0,0],"!osu 4274117",[100,"玩家A"]]}`)
	ev, ok := ParseCommand(21452505, danmu)
	if !ok {
		t.Fatal("expected DANMU_MSG to parse")
	}
	if ev.Type != "message" || ev.Origin != 21452505 || ev.Username != "玩家A" || ev.Message != "!osu 4274117" || ev.SendType != 0 {
		t.Fatalf("unexpected danmu event: %#v", ev)
	}

	lottery := []byte(`{"cmd":"DANMU_MSG","info":[[0,1,25,16777215,1,2,0,"",0,2],"抽奖口令 osu 12345",[100,"玩家B"]]}`)
	ev, ok = ParseCommand(21452505, lottery)
	if !ok || ev.SendType != 2 {
		t.Fatalf("expected lottery sendType=2, got ok=%v ev=%#v", ok, ev)
	}

	sc := []byte(`{"cmd":"SUPER_CHAT_MESSAGE","data":{"message":"osu.ppy.sh/b/4274117","user_info":{"uname":"大佬"}}}`)
	ev, ok = ParseCommand(21452505, sc)
	if !ok || ev.Type != "superchat" || ev.Username != "大佬" || ev.Message != "osu.ppy.sh/b/4274117" {
		t.Fatalf("unexpected superchat event: ok=%v ev=%#v", ok, ev)
	}

	gift := []byte(`{"cmd":"SEND_GIFT","data":{"giftName":"辣条"}}`)
	if _, ok := ParseCommand(21452505, gift); ok {
		t.Fatal("expected SEND_GIFT to be ignored")
	}
}

func TestClientEndToEndMockServer(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	var (
		mu             sync.Mutex
		gotAuthRoomID  int64
		gotAuthUID     int64
		gotAuthKey     string
		gotAuthBuvid   string
		gotHeartbeats  int
		gotDanmuWbiRid bool
	)

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		// 1. Expect Auth packet
		_, frame, err := conn.ReadMessage()
		if err != nil {
			return
		}
		pkts, err := DecodePackets(frame)
		if err != nil || len(pkts) != 1 || pkts[0].Operation != OpAuth {
			return
		}
		var auth struct {
			UID    int64  `json:"uid"`
			RoomID int64  `json:"roomid"`
			Key    string `json:"key"`
			Buvid  string `json:"buvid"`
		}
		_ = json.Unmarshal(pkts[0].Body, &auth)
		mu.Lock()
		gotAuthRoomID = auth.RoomID
		gotAuthUID = auth.UID
		gotAuthKey = auth.Key
		gotAuthBuvid = auth.Buvid
		mu.Unlock()

		// 2. Send AuthReply OK
		_ = conn.WriteMessage(websocket.BinaryMessage, EncodePacket(ProtoInt, OpAuthReply, 1, []byte(`{"code":0}`)))

		// 3. Push a Brotli-compressed DANMU_MSG + SUPER_CHAT_MESSAGE bundle
		inner := append(
			EncodePacket(ProtoJSON, OpMessage, 1, []byte(`{"cmd":"DANMU_MSG","info":[[0,1,25,16777215,1,2,0,"",0,0],"osu 4274117",[1,"Tester"]]}`)),
			EncodePacket(ProtoJSON, OpMessage, 1, []byte(`{"cmd":"SUPER_CHAT_MESSAGE","data":{"message":"osu.ppy.sh/s/2041750","user_info":{"uname":"SCUser"}}}`))...,
		)
		var bbuf bytes.Buffer
		bw := brotli.NewWriter(&bbuf)
		_, _ = bw.Write(inner)
		_ = bw.Close()
		_ = conn.WriteMessage(websocket.BinaryMessage, EncodePacket(ProtoBrotli, OpMessage, 1, bbuf.Bytes()))

		// 4. Read heartbeats until client closes
		for {
			_, hbFrame, err := conn.ReadMessage()
			if err != nil {
				return
			}
			hbPkts, err := DecodePackets(hbFrame)
			if err == nil && len(hbPkts) > 0 && hbPkts[0].Operation == OpHeartbeat {
				mu.Lock()
				gotHeartbeats++
				mu.Unlock()
				_ = conn.WriteMessage(websocket.BinaryMessage, EncodePacket(ProtoInt, OpHeartbeatReply, 1, []byte{0, 0, 0, 42}))
			}
		}
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/room_init":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"room_id": 21452505},
			})
		case "/spi":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"b_3": "MOCK-BUVID3-INFOC"},
			})
		case "/nav":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"isLogin": true,
					"mid":     666888,
					"wbi_img": map[string]any{
						"img_url": "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
						"sub_url": "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
					},
				},
			})
		case "/getDanmuInfo":
			if r.URL.Query().Get("w_rid") != "" && r.URL.Query().Get("wts") != "" {
				mu.Lock()
				gotDanmuWbiRid = true
				mu.Unlock()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"token": "MOCK-DANMU-TOKEN",
					"host_list": []map[string]any{
						{"host": wsURL, "wss_port": 443},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	client := New(777, "SESSDATA=mock_sessdata")
	client.HTTPClient = apiSrv.Client()
	client.RoomInitURL = apiSrv.URL + "/room_init"
	client.SpiURL = apiSrv.URL + "/spi"
	client.NavURL = apiSrv.URL + "/nav"
	client.DanmuInfoURL = apiSrv.URL + "/getDanmuInfo"
	client.HeartbeatInterval = 50 * time.Millisecond
	client.ReadTimeout = 5 * time.Second

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var events []IncomingEvent
	var connectedStatus StatusInfo
	doneEvents := make(chan struct{})
	var once sync.Once

	go client.Run(
		ctx,
		func(ev IncomingEvent) {
			mu.Lock()
			events = append(events, ev)
			count := len(events)
			mu.Unlock()
			if count >= 2 {
				once.Do(func() { close(doneEvents) })
			}
		},
		func(st StatusInfo) {
			if st.Status == "connected" {
				mu.Lock()
				connectedStatus = st
				mu.Unlock()
			}
		},
	)

	select {
	case <-doneEvents:
	case <-ctx.Done():
		t.Fatal("timed out waiting for mock Bilibili events")
	}

	// Wait briefly to confirm at least one heartbeat was received
	time.Sleep(80 * time.Millisecond)
	cancel()

	mu.Lock()
	defer mu.Unlock()

	if !gotDanmuWbiRid {
		t.Fatal("expected WBI signature params (w_rid/wts) in getDanmuInfo request")
	}
	if gotAuthRoomID != 21452505 || gotAuthUID != 666888 || gotAuthKey != "MOCK-DANMU-TOKEN" || gotAuthBuvid != "MOCK-BUVID3-INFOC" {
		t.Fatalf("unexpected auth payload: room=%d uid=%d key=%q buvid=%q", gotAuthRoomID, gotAuthUID, gotAuthKey, gotAuthBuvid)
	}
	if gotHeartbeats < 1 {
		t.Fatalf("expected >=1 heartbeat, got %d", gotHeartbeats)
	}
	if connectedStatus.RealRoomID != 21452505 {
		t.Fatalf("expected connected RealRoomID=21452505, got %#v", connectedStatus)
	}
	if len(events) != 2 || events[0].Message != "osu 4274117" || events[1].Type != "superchat" {
		t.Fatalf("unexpected received events: %#v", events)
	}
}
