package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const defaultPort = 5000

type readGroup struct {
	id      string
	name    string
	device  string
	address uint32
	count   uint16
}

// Schema describes one PLC endpoint and any number of contiguous D or M reads.
func Schema() map[string]any {
	return map[string]any{
		"type": "object", "title": "三菱 MC / SLMP 1E/3E/4E 二进制 TCP",
		"required": []string{"host", "groups"},
		"properties": map[string]any{
			"frame":      map[string]any{"type": "string", "title": "二进制帧类型", "enum": []string{"1E", "3E", "4E"}, "default": "3E"},
			"host":       map[string]any{"type": "string", "title": "PLC 主机名或 IP"},
			"port":       map[string]any{"type": "integer", "title": "TCP 端口", "default": defaultPort},
			"network":    map[string]any{"type": "integer", "title": "网络号", "default": 0},
			"pc":         map[string]any{"type": "integer", "title": "PC 号", "default": 255},
			"io":         map[string]any{"type": "integer", "title": "请求目标模块 I/O 号", "default": 1023},
			"station":    map[string]any{"type": "integer", "title": "目标模块站号", "default": 0},
			"timeout_ms": map[string]any{"type": "integer", "title": "单次连接超时毫秒", "default": 3000},
			"groups": map[string]any{"type": "array", "title": "连续读取组", "minItems": 1, "items": map[string]any{
				"type": "object", "required": []string{"name", "device", "address", "count"},
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "title": "组名称"},
					"device":  map[string]any{"type": "string", "enum": []string{"D", "M"}, "title": "软元件类型"},
					"address": map[string]any{"type": "integer", "minimum": 0, "title": "起始软元件号（十进制）"},
					"count":   map[string]any{"type": "integer", "minimum": 1, "maximum": 960, "title": "连续点数"},
				},
			}},
		},
	}
}

// Discover returns configured read groups as stable platform devices. It does
// not probe or mutate a PLC, which keeps discovery safe and deterministic.
func Discover(_ context.Context, cfg map[string]any) ([]Device, error) {
	groups, err := parseGroups(cfg)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(groups))
	for _, g := range groups {
		out = append(out, Device{ID: g.id, Name: g.name, Description: fmt.Sprintf("%s%d-%d 的连续读取", g.device, g.address, uint64(g.address)+uint64(g.count)-1)})
	}
	return out, nil
}

// Collect opens one TCP connection per endpoint and issues one MC batch read
// per configured group (1E 00/01 or 3E/4E 0401). D values are uint16, M values are bool.
func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	groups, err := parseGroups(cfg)
	if err != nil {
		return nil, err
	}
	addr, timeout, route, err := endpoint(cfg)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect SLMP endpoint %s: %w", addr, err)
	}
	defer conn.Close()
	out := make(map[string]map[string]any, len(groups))
	kind, _ := frameType(cfg) // already validated by parseGroups
	for i, g := range groups {
		if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
			return nil, err
		}
		values, err := readGroupValues(conn, route, g, kind, uint16(i+1))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", g.id, err)
		}
		out[g.id] = values
	}
	return out, nil
}

func frameType(cfg map[string]any) (string, error) {
	if v, exists := cfg["frame"]; exists {
		if s, ok := v.(string); ok {
			switch strings.ToUpper(strings.TrimSpace(s)) {
			case "", "3E":
				return "3E", nil
			case "1E":
				return "1E", nil
			case "4E":
				return "4E", nil
			}
		}
		return "", fmt.Errorf("frame must be 1E, 3E or 4E")
	}
	return "3E", nil
}

func parseGroups(cfg map[string]any) ([]readGroup, error) {
	kind, err := frameType(cfg)
	if err != nil {
		return nil, err
	}
	if kind == "1E" && (intOr(cfg["network"], 0) != 0 || intOr(cfg["io"], 1023) != 1023 || intOr(cfg["station"], 0) != 0) {
		return nil, fmt.Errorf("1E only supports PC routing; network/io/station must be defaults")
	}
	raw, ok := cfg["groups"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("groups must be a non-empty array")
	}
	out := make([]readGroup, 0, len(raw))
	seen := map[string]bool{}
	for i, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("groups[%d] must be an object", i)
		}
		name, _ := m["name"].(string)
		name = strings.TrimSpace(name)
		device, _ := m["device"].(string)
		device = strings.ToUpper(strings.TrimSpace(device))
		address, okA := integer(m["address"])
		count, okC := integer(m["count"])
		if name == "" || (device != "D" && device != "M") || !okA || !okC || address < 0 || address > 0xffffff || count < 1 || count > 960 {
			return nil, fmt.Errorf("groups[%d] requires name, D/M device, address 0..16777215 and count 1..960", i)
		}
		if kind == "1E" && ((device == "D" && count > 64) || (device == "M" && count > 256)) {
			return nil, fmt.Errorf("groups[%d]: 1E supports at most 64 D words or 256 M bits per group", i)
		}
		if address+count-1 > 0xffffff {
			return nil, fmt.Errorf("groups[%d] address range overflows", i)
		}
		id := fmt.Sprintf("%s_%s_%d_%d", strings.ToLower(device), name, address, count)
		if seen[id] {
			return nil, fmt.Errorf("duplicate group identity %q", id)
		}
		seen[id] = true
		out = append(out, readGroup{id: id, name: name, device: device, address: uint32(address), count: uint16(count)})
	}
	return out, nil
}

func endpoint(cfg map[string]any) (string, time.Duration, [5]byte, error) {
	host, _ := cfg["host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		return "", 0, [5]byte{}, fmt.Errorf("host is required")
	}
	port := intOr(cfg["port"], defaultPort)
	network := intOr(cfg["network"], 0)
	pc := intOr(cfg["pc"], 255)
	ioNo := intOr(cfg["io"], 1023)
	station := intOr(cfg["station"], 0)
	if port < 1 || port > 65535 || network < 0 || network > 255 || pc < 0 || pc > 255 || ioNo < 0 || ioNo > 65535 || station < 0 || station > 255 {
		return "", 0, [5]byte{}, fmt.Errorf("invalid SLMP route or TCP port")
	}
	timeoutMS := intOr(cfg["timeout_ms"], 3000)
	if timeoutMS < 100 || timeoutMS > 60000 {
		return "", 0, [5]byte{}, fmt.Errorf("timeout_ms must be 100..60000")
	}
	var route [5]byte
	route[0] = byte(network)
	route[1] = byte(pc)
	binary.LittleEndian.PutUint16(route[2:], uint16(ioNo))
	route[4] = byte(station)
	return net.JoinHostPort(host, strconv.Itoa(port)), time.Duration(timeoutMS) * time.Millisecond, route, nil
}

func readGroupValues(conn net.Conn, route [5]byte, g readGroup, kind string, serial uint16) (map[string]any, error) {
	if kind == "1E" {
		return read1E(conn, route[1], g)
	}
	// 3E and 4E binary requests share route, length and command fields.
	// 4E adds a little-endian serial number and two zero reserved bytes.
	payload := make([]byte, 12)
	binary.LittleEndian.PutUint16(payload[0:2], 0x0010) // monitoring timer, 1.0 s
	binary.LittleEndian.PutUint16(payload[2:4], 0x0401)
	if g.device == "M" {
		binary.LittleEndian.PutUint16(payload[4:6], 0x0001)
	}
	payload[6] = byte(g.address)
	payload[7] = byte(g.address >> 8)
	payload[8] = byte(g.address >> 16)
	if g.device == "D" {
		payload[9] = 0xA8
	} else {
		payload[9] = 0x90
	}
	binary.LittleEndian.PutUint16(payload[10:12], g.count)
	headerSize, routeOffset := 9, 2
	requestCode, responseCode := byte(0x50), byte(0xD0)
	if kind == "4E" {
		headerSize, routeOffset = 13, 6
		requestCode, responseCode = 0x54, 0xD4
	}
	frame := make([]byte, headerSize+len(payload))
	frame[0] = requestCode
	if kind == "4E" {
		binary.LittleEndian.PutUint16(frame[2:4], serial)
	}
	copy(frame[routeOffset:routeOffset+5], route[:])
	binary.LittleEndian.PutUint16(frame[headerSize-2:], uint16(len(payload)))
	copy(frame[headerSize:], payload)
	if err := writeFull(conn, frame); err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	header := make([]byte, headerSize)
	if _, err := readFull(conn, header); err != nil {
		return nil, fmt.Errorf("read response header: %w", err)
	}
	if header[0] != responseCode || header[1] != 0x00 {
		return nil, fmt.Errorf("unexpected response subheader %x", header[:2])
	}
	if kind == "4E" && (binary.LittleEndian.Uint16(header[2:4]) != serial || header[4] != 0 || header[5] != 0) {
		return nil, fmt.Errorf("invalid 4E response serial/reserved bytes")
	}
	length := int(binary.LittleEndian.Uint16(header[headerSize-2:]))
	if length < 2 || length > 2+max(9, int(g.count)*2) {
		return nil, fmt.Errorf("invalid response length %d", length)
	}
	body := make([]byte, length)
	if _, err := readFull(conn, body); err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	code := binary.LittleEndian.Uint16(body[:2])
	if code != 0 {
		return nil, fmt.Errorf("PLC end code 0x%04X", code)
	}
	return decodeData(g, body[2:])
}

// A-compatible 1E uses a one-byte command and result code, no length field.
func read1E(conn net.Conn, pc byte, g readGroup) (map[string]any, error) {
	request := make([]byte, 12)
	request[0], request[1] = 0x01, pc
	if g.device == "M" {
		request[0] = 0x00
	}
	binary.LittleEndian.PutUint16(request[2:4], 0x0010)
	binary.LittleEndian.PutUint32(request[4:8], g.address)
	request[8], request[9] = 0x20, g.device[0]
	request[10] = byte(g.count) // 256 points is encoded as zero
	if err := writeFull(conn, request); err != nil {
		return nil, err
	}
	header := make([]byte, 2)
	if _, err := readFull(conn, header); err != nil {
		return nil, err
	}
	if header[0] != request[0]+0x80 {
		return nil, fmt.Errorf("unexpected 1E response subheader 0x%02X", header[0])
	}
	if header[1] != 0 {
		return nil, fmt.Errorf("PLC 1E end code 0x%02X", header[1])
	}
	size := int(g.count) * 2
	if g.device == "M" {
		size = (int(g.count) + 1) / 2
	}
	data := make([]byte, size)
	if _, err := readFull(conn, data); err != nil {
		return nil, err
	}
	return decodeData(g, data)
}

func decodeData(g readGroup, data []byte) (map[string]any, error) {
	size := int(g.count) * 2
	if g.device == "M" {
		size = (int(g.count) + 1) / 2
	}
	if len(data) != size {
		return nil, fmt.Errorf("%s response has %d data bytes, want %d", g.device, len(data), size)
	}
	values := make(map[string]any, g.count)
	for i := 0; i < int(g.count); i++ {
		key := fmt.Sprintf("%s%d", g.device, uint64(g.address)+uint64(i))
		if g.device == "D" {
			values[key] = binary.LittleEndian.Uint16(data[i*2:])
		} else {
			packed := data[i/2]
			// First point occupies the high nibble, second the low nibble.
			bit := packed >> 4
			if i%2 == 1 {
				bit = packed & 0x0f
			}
			if bit > 1 {
				return nil, fmt.Errorf("invalid bit nibble 0x%X at %s", bit, key)
			}
			values[key] = bit == 1
		}
	}
	return values, nil
}

func readFull(r net.Conn, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		k, err := r.Read(b[n:])
		n += k
		if err != nil {
			return n, err
		}
		if k == 0 {
			return n, fmt.Errorf("empty read")
		}
	}
	return n, nil
}
func writeFull(w net.Conn, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("empty write")
		}
		b = b[n:]
	}
	return nil
}
func integer(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if x == float64(int(x)) {
			return int(x), true
		}
	case jsonNumber:
		n, err := strconv.Atoi(string(x))
		return n, err == nil
	}
	return 0, false
}

type jsonNumber string

func intOr(v any, fallback int) int {
	n, ok := integer(v)
	if !ok {
		return fallback
	}
	return n
}
