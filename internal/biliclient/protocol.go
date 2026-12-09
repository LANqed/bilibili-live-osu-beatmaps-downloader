package biliclient

import (
	"bytes"
	"compress/zlib"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
)

const (
	headerLength = 16

	ProtoJSON   uint16 = 0
	ProtoInt    uint16 = 1
	ProtoZlib   uint16 = 2
	ProtoBrotli uint16 = 3

	OpHeartbeat      uint32 = 2
	OpHeartbeatReply uint32 = 3
	OpMessage        uint32 = 5
	OpAuth           uint32 = 7
	OpAuthReply      uint32 = 8
)

const maxDecodeDepth = 5

var mixinKeyEncTab = [64]int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

type Packet struct {
	ProtoVer  uint16
	Operation uint32
	Sequence  uint32
	Body      []byte
}

// EncodePacket encodes a Bilibili live binary WebSocket packet with a 16-byte big-endian header.
func EncodePacket(protoVer uint16, op uint32, seq uint32, body []byte) []byte {
	totalLen := headerLength + len(body)
	buf := make([]byte, totalLen)
	binary.BigEndian.PutUint32(buf[0:4], uint32(totalLen))
	binary.BigEndian.PutUint16(buf[4:6], headerLength)
	binary.BigEndian.PutUint16(buf[6:8], protoVer)
	binary.BigEndian.PutUint32(buf[8:12], op)
	binary.BigEndian.PutUint32(buf[12:16], seq)
	copy(buf[headerLength:], body)
	return buf
}

// DecodePackets recursively decodes one or more Bilibili live packets, decompressing
// Zlib (protover=2) and Brotli (protover=3) frames as needed.
func DecodePackets(data []byte) ([]Packet, error) {
	return decodePacketsDepth(data, 0)
}

func decodePacketsDepth(data []byte, depth int) ([]Packet, error) {
	if depth > maxDecodeDepth {
		return nil, errors.New("packet nesting too deep")
	}

	var out []Packet
	for len(data) >= headerLength {
		packLen := binary.BigEndian.Uint32(data[0:4])
		hdrLen := binary.BigEndian.Uint16(data[4:6])
		protoVer := binary.BigEndian.Uint16(data[6:8])
		op := binary.BigEndian.Uint32(data[8:12])
		seq := binary.BigEndian.Uint32(data[12:16])

		if hdrLen < headerLength || packLen < uint32(hdrLen) || int(packLen) > len(data) {
			return out, fmt.Errorf("invalid packet header: packLen=%d headerLen=%d remaining=%d", packLen, hdrLen, len(data))
		}

		body := data[hdrLen:packLen]
		data = data[packLen:]

		switch {
		case op == OpMessage && protoVer == ProtoZlib:
			inflated, err := decompressZlib(body)
			if err != nil {
				return out, fmt.Errorf("zlib decompress: %w", err)
			}
			nested, err := decodePacketsDepth(inflated, depth+1)
			if err != nil {
				return out, err
			}
			out = append(out, nested...)
		case op == OpMessage && protoVer == ProtoBrotli:
			inflated, err := decompressBrotli(body)
			if err != nil {
				return out, fmt.Errorf("brotli decompress: %w", err)
			}
			nested, err := decodePacketsDepth(inflated, depth+1)
			if err != nil {
				return out, err
			}
			out = append(out, nested...)
		default:
			bodyCopy := make([]byte, len(body))
			copy(bodyCopy, body)
			out = append(out, Packet{
				ProtoVer:  protoVer,
				Operation: op,
				Sequence:  seq,
				Body:      bodyCopy,
			})
		}
	}
	return out, nil
}

func decompressZlib(src []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func decompressBrotli(src []byte) ([]byte, error) {
	r := brotli.NewReader(bytes.NewReader(src))
	return io.ReadAll(r)
}

// GetMixinKey generates the 32-character WBI signing key from imgKey + subKey.
func GetMixinKey(imgKey, subKey string) string {
	orig := imgKey + subKey
	var b strings.Builder
	b.Grow(32)
	for _, idx := range mixinKeyEncTab {
		if idx < len(orig) {
			b.WriteByte(orig[idx])
			if b.Len() == 32 {
				break
			}
		}
	}
	return b.String()
}

// SignWBI returns a signed URL query string containing wts and w_rid.
func SignWBI(params map[string]string, imgKey, subKey string, now time.Time) string {
	mixinKey := GetMixinKey(imgKey, subKey)
	signed := make(map[string]string, len(params)+1)
	for k, v := range params {
		signed[k] = sanitizeWBIValue(v)
	}
	signed["wts"] = strconv.FormatInt(now.Unix(), 10)

	keys := make([]string, 0, len(signed))
	for k := range signed {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		encodedVal := strings.ReplaceAll(url.QueryEscape(signed[k]), "+", "%20")
		parts = append(parts, url.QueryEscape(k)+"="+encodedVal)
	}
	query := strings.Join(parts, "&")
	sum := md5.Sum([]byte(query + mixinKey))
	wRid := hex.EncodeToString(sum[:])
	return query + "&w_rid=" + wRid
}

func sanitizeWBIValue(v string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '!', '\'', '(', ')', '*':
			return -1
		default:
			return r
		}
	}, v)
}

func extractWBIKey(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	if idx := strings.LastIndexByte(rawURL, '/'); idx >= 0 {
		rawURL = rawURL[idx+1:]
	}
	if dot := strings.IndexByte(rawURL, '.'); dot >= 0 {
		rawURL = rawURL[:dot]
	}
	return rawURL
}

// NormalizeCookie normalizes a user-supplied Bilibili Cookie or bare SESSDATA value.
func NormalizeCookie(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "Cookie:")
	s = strings.TrimPrefix(s, "cookie:")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "=") {
		return "SESSDATA=" + s
	}
	return s
}

// ExtractCookieValue returns the value for key in a semicolon-separated Cookie string.
func ExtractCookieValue(cookie, key string) string {
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		eq := strings.IndexByte(part, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(part[:eq])
		if strings.EqualFold(k, key) {
			return strings.TrimSpace(part[eq+1:])
		}
	}
	return ""
}

// ParseCommand parses a Bilibili live JSON command payload into an IncomingEvent.
// Returns (ev, true) for DANMU_MSG and SUPER_CHAT_MESSAGE events, and (_, false) for other commands.
func ParseCommand(roomID int64, payload []byte) (IncomingEvent, bool) {
	var envelope struct {
		Cmd  string          `json:"cmd"`
		Info json.RawMessage `json:"info"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return IncomingEvent{}, false
	}

	cmd := envelope.Cmd
	switch {
	case cmd == "DANMU_MSG" || strings.HasPrefix(cmd, "DANMU_MSG:"):
		return parseDanmuMsg(roomID, envelope.Info)
	case cmd == "SUPER_CHAT_MESSAGE":
		return parseSuperChat(roomID, envelope.Data)
	default:
		return IncomingEvent{}, false
	}
}

func parseDanmuMsg(roomID int64, rawInfo json.RawMessage) (IncomingEvent, bool) {
	var info []json.RawMessage
	if err := json.Unmarshal(rawInfo, &info); err != nil || len(info) < 3 {
		return IncomingEvent{}, false
	}

	var message string
	if err := json.Unmarshal(info[1], &message); err != nil {
		return IncomingEvent{}, false
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return IncomingEvent{}, false
	}

	var userArr []json.RawMessage
	username := ""
	if err := json.Unmarshal(info[2], &userArr); err == nil && len(userArr) >= 2 {
		_ = json.Unmarshal(userArr[1], &username)
	}

	sendType := 0
	var metaArr []json.RawMessage
	if err := json.Unmarshal(info[0], &metaArr); err == nil {
		if len(metaArr) > 9 {
			var st int
			if err := json.Unmarshal(metaArr[9], &st); err == nil {
				sendType = st
			}
		}
		// Fallback username from info[0][15].user.base.name when info[2][1] is empty.
		if username == "" && len(metaArr) > 15 {
			var ext struct {
				User struct {
					Base struct {
						Name string `json:"name"`
					} `json:"base"`
				} `json:"user"`
			}
			if err := json.Unmarshal(metaArr[15], &ext); err == nil && ext.User.Base.Name != "" {
				username = ext.User.Base.Name
			}
		}
	}

	if username == "" {
		username = "匿名观众"
	}

	return IncomingEvent{
		Type:     "message",
		Origin:   roomID,
		Username: username,
		Message:  message,
		SendType: sendType,
	}, true
}

func parseSuperChat(roomID int64, rawData json.RawMessage) (IncomingEvent, bool) {
	var data struct {
		Message  string `json:"message"`
		UserInfo struct {
			Uname string `json:"uname"`
		} `json:"user_info"`
	}
	if err := json.Unmarshal(rawData, &data); err != nil {
		return IncomingEvent{}, false
	}
	msg := strings.TrimSpace(data.Message)
	if msg == "" {
		return IncomingEvent{}, false
	}
	uname := strings.TrimSpace(data.UserInfo.Uname)
	if uname == "" {
		uname = "醒目留言观众"
	}
	return IncomingEvent{
		Type:     "superchat",
		Origin:   roomID,
		Username: uname,
		Message:  msg,
	}, true
}
