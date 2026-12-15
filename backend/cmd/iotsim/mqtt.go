// 纯标准库 MQTT 3.1.1 客户端：支持账号密码认证、QoS 0/1 发布、PUBACK 确认、心跳与断线重连
package main

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Publisher 抽象 MQTT 发布器，便于运行期连接 EMQX 与单测注入 Mock
type Publisher interface {
	Publish(topic string, qos byte, payload []byte) error
	Close() error
}

// DryRunPublisher 干跑模式下的空发布器，仅统计吞吐而不建立网络连接
type DryRunPublisher struct{}

func (DryRunPublisher) Publish(_ string, _ byte, _ []byte) error { return nil }
func (DryRunPublisher) Close() error                             { return nil }

// MQTTClient 基于 net.Conn 实现轻量 MQTT 3.1.1 客户端
type MQTTClient struct {
	addr         string
	useTLS       bool
	clientID     string
	username     string
	password     string
	deviceKeyDir string
	keepAliveSec uint16
	dialTimeout  time.Duration
	ackTimeout   time.Duration

	writeMu sync.Mutex
	connMu  sync.Mutex
	conn    net.Conn
	done    chan struct{}
	closed  bool

	nextPacketID uint16
	pending      map[uint16]chan struct{}
}

// NewMQTTClient 解析 Broker URL 并构造客户端（不打印口令）
func NewMQTTClient(brokerURL, clientID, username, password string) (*MQTTClient, error) {
	addr, useTLS, err := parseMQTTURL(brokerURL)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(clientID) == "" {
		clientID = "sw-iot-sim"
	}
	c := &MQTTClient{
		addr:         addr,
		useTLS:       useTLS,
		clientID:     clientID,
		username:     username,
		password:     password,
		keepAliveSec: 30,
		dialTimeout:  10 * time.Second,
		ackTimeout:   5 * time.Second,
		pending:      make(map[uint16]chan struct{}),
	}
	if keyDir := strings.TrimSpace(os.Getenv("SW_IOT_DEVICE_KEY_DIR")); keyDir != "" {
		resolved, err := t29i3KeyDirectory(keyDir)
		if err != nil {
			return nil, err
		}
		c.deviceKeyDir = resolved
	}
	return c, nil
}

func parseMQTTURL(raw string) (addr string, useTLS bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, errors.New("MQTT 地址不能为空")
	}
	if !strings.Contains(s, "://") {
		s = "mqtt://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", false, fmt.Errorf("解析 MQTT 地址失败: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "mqtt", "tcp":
		useTLS = false
	case "mqtts", "ssl", "tls":
		useTLS = true
	default:
		return "", false, fmt.Errorf("不支持的 MQTT 协议头: %s", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return "", false, errors.New("MQTT 主机名为空")
	}
	port := u.Port()
	if port == "" {
		if useTLS {
			port = "8883"
		} else {
			port = "1883"
		}
	}
	return net.JoinHostPort(host, port), useTLS, nil
}

// Connect 建立 TCP/TLS 连接并完成 MQTT CONNECT / CONNACK 握手
func (c *MQTTClient) Connect() error {
	if strings.TrimSpace(c.username) == "" || strings.TrimSpace(c.password) == "" {
		return errors.New("MQTT 账号或口令为空，拒绝连接")
	}
	c.connMu.Lock()
	if c.closed {
		c.connMu.Unlock()
		return errors.New("MQTT 客户端已关闭")
	}
	if c.conn != nil {
		c.connMu.Unlock()
		return nil
	}
	c.connMu.Unlock()

	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: c.dialTimeout}
	if c.useTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", c.addr, &tls.Config{MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.Dial("tcp", c.addr)
	}
	if err != nil {
		return fmt.Errorf("连接 MQTT Broker(%s) 失败: %w", c.addr, err)
	}

	_ = conn.SetDeadline(time.Now().Add(c.dialTimeout))
	pkt := encodeConnectPacket(c.clientID, c.username, c.password, c.keepAliveSec)
	if _, err := conn.Write(pkt); err != nil {
		_ = conn.Close()
		return fmt.Errorf("发送 CONNECT 失败: %w", err)
	}

	br := bufio.NewReader(conn)
	ptype, _, payload, err := readPacket(br)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("读取 CONNACK 失败: %w", err)
	}
	if ptype != 0x20 || len(payload) < 2 {
		_ = conn.Close()
		return fmt.Errorf("非法 CONNACK 响应: type=0x%02x len=%d", ptype, len(payload))
	}
	if rc := payload[1]; rc != 0 {
		_ = conn.Close()
		return fmt.Errorf("MQTT 认证/连接被拒绝: code=%d (%s)", rc, connackReason(rc))
	}
	_ = conn.SetDeadline(time.Time{})

	c.connMu.Lock()
	if c.closed {
		c.connMu.Unlock()
		_ = conn.Close()
		return errors.New("MQTT 客户端已关闭")
	}
	// 如果并发期间已有连接建立，关闭新连接并复用
	if c.conn != nil {
		c.connMu.Unlock()
		_ = conn.Close()
		return nil
	}
	done := make(chan struct{})
	c.conn = conn
	c.done = done
	c.connMu.Unlock()

	go c.readLoop(conn, br, done)
	go c.pingLoop(conn, done)
	return nil
}

// Publish 发送一条 MQTT 消息；若处于断线状态会自动重连一次并补发
func (c *MQTTClient) Publish(topic string, qos byte, payload []byte) error {
	var err error
	payload, err = c.signTelemetry(topic, payload)
	if err != nil {
		return err
	}
	if qos > 1 {
		qos = 1
	}
	err = c.publishOnce(topic, qos, payload)
	if err == nil {
		return nil
	}
	// 首次失败可能是底层连接刚好断开，重建连接后重试一次
	if connErr := c.Connect(); connErr != nil {
		return err
	}
	return c.publishOnce(topic, qos, payload)
}

func (c *MQTTClient) signTelemetry(topic string, payload []byte) ([]byte, error) {
	parts := strings.Split(topic, "/")
	if len(parts) != 6 || parts[0] != "sw" || parts[1] != "v1" || parts[5] != "telemetry" {
		return payload, nil
	}
	if c.deviceKeyDir == "" {
		return nil, errors.New("device key directory is not configured")
	}
	secret, err := t29i3ReadDeviceKey(c.deviceKeyDir, parts[4])
	if err != nil {
		return nil, err
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(payload, &body); err != nil || body == nil {
		return nil, errors.New("遥测 JSON 无效")
	}
	delete(body, "auth")
	canonical, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("遥测 JSON 无效")
	}
	var nonceRaw [16]byte
	if _, err := rand.Read(nonceRaw[:]); err != nil {
		return nil, errors.New("生成认证随机数失败")
	}
	nonce := hex.EncodeToString(nonceRaw[:])
	ts := time.Now().UnixMilli()
	key, err := hex.DecodeString(secret)
	if err != nil {
		return nil, errors.New("设备认证摘要无效")
	}
	digest := sha256.Sum256(canonical)
	message := topic + "\n" + strconv.FormatInt(ts, 10) + "\n" + nonce + "\n" + hex.EncodeToString(digest[:])
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	authRaw, _ := json.Marshal(map[string]any{"ts": ts, "nonce": nonce, "sig": hex.EncodeToString(mac.Sum(nil))})
	body["auth"] = authRaw
	out, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("遥测 JSON 无效")
	}
	return out, nil
}

func t29i3KeyDirectory(raw string) (string, error) {
	if !filepath.IsAbs(raw) {
		return "", errors.New("device key directory must be an absolute path")
	}
	dir, err := filepath.EvalSymlinks(raw)
	if err != nil {
		return "", errors.New("device key directory unavailable")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return "", errors.New("device key directory must have mode 0700")
	}
	return dir, nil
}

func t29i3ReadDeviceKey(dir, code string) (string, error) {
	if code == "" || len(code) > 128 {
		return "", errors.New("invalid device identity")
	}
	name := sha256.Sum256([]byte("sw/iot/device-key/v1\x00" + code))
	path := filepath.Join(dir, hex.EncodeToString(name[:])+".key")
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", errors.New("device key unavailable")
	}
	f := os.NewFile(uintptr(fd), "device-key")
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != sha256.Size*2 {
		return "", errors.New("device key must be a 0600 regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, sha256.Size*2+1))
	if err != nil || len(data) != sha256.Size*2 {
		return "", errors.New("device key invalid")
	}
	key, err := hex.DecodeString(string(data))
	if err != nil || len(key) != sha256.Size {
		return "", errors.New("device key invalid")
	}
	return string(data), nil
}

func (c *MQTTClient) publishOnce(topic string, qos byte, payload []byte) error {
	c.connMu.Lock()
	if c.closed {
		c.connMu.Unlock()
		return errors.New("MQTT 客户端已关闭")
	}
	conn := c.conn
	done := c.done
	var pid uint16
	var ackCh chan struct{}
	if conn != nil && qos == 1 {
		c.nextPacketID++
		if c.nextPacketID == 0 {
			c.nextPacketID = 1
		}
		pid = c.nextPacketID
		ackCh = make(chan struct{}, 1)
		c.pending[pid] = ackCh
	}
	c.connMu.Unlock()

	if conn == nil {
		if err := c.Connect(); err != nil {
			return err
		}
		return c.publishOnce(topic, qos, payload)
	}

	if qos == 1 {
		defer func() {
			c.connMu.Lock()
			delete(c.pending, pid)
			c.connMu.Unlock()
		}()
	}

	pkt := encodePublishPacket(topic, qos, pid, payload)
	c.writeMu.Lock()
	_ = conn.SetWriteDeadline(time.Now().Add(c.ackTimeout))
	_, err := conn.Write(pkt)
	_ = conn.SetWriteDeadline(time.Time{})
	c.writeMu.Unlock()
	if err != nil {
		c.dropConn(conn)
		return fmt.Errorf("发送 PUBLISH 失败: %w", err)
	}

	if qos == 0 {
		return nil
	}

	timer := time.NewTimer(c.ackTimeout)
	defer timer.Stop()
	select {
	case <-ackCh:
		return nil
	case <-done:
		return errors.New("等待 PUBACK 期间连接断开")
	case <-timer.C:
		c.dropConn(conn)
		return errors.New("等待 PUBACK 超时")
	}
}

// Close 发送 DISCONNECT 并关闭连接与后台协程
func (c *MQTTClient) Close() error {
	c.connMu.Lock()
	if c.closed {
		c.connMu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	done := c.done
	c.conn = nil
	c.done = nil
	c.connMu.Unlock()

	if conn != nil {
		c.writeMu.Lock()
		_ = conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		_, _ = conn.Write([]byte{0xE0, 0x00}) // DISCONNECT
		c.writeMu.Unlock()
		_ = conn.Close()
	}
	if done != nil {
		select {
		case <-done:
		default:
			close(done)
		}
	}
	return nil
}

func (c *MQTTClient) dropConn(target net.Conn) {
	c.connMu.Lock()
	if c.conn == target {
		c.conn = nil
		if c.done != nil {
			select {
			case <-c.done:
			default:
				close(c.done)
			}
			c.done = nil
		}
		for pid, ch := range c.pending {
			delete(c.pending, pid)
			close(ch)
		}
	}
	c.connMu.Unlock()
	if target != nil {
		_ = target.Close()
	}
}

func (c *MQTTClient) readLoop(conn net.Conn, br *bufio.Reader, done chan struct{}) {
	defer c.dropConn(conn)
	for {
		ptype, _, payload, err := readPacket(br)
		if err != nil {
			return
		}
		switch ptype & 0xF0 {
		case 0x40: // PUBACK
			if len(payload) >= 2 {
				pid := binary.BigEndian.Uint16(payload[:2])
				c.connMu.Lock()
				if ch, ok := c.pending[pid]; ok {
					delete(c.pending, pid)
					select {
					case ch <- struct{}{}:
					default:
					}
				}
				c.connMu.Unlock()
			}
		case 0xD0: // PINGRESP
			// 心跳正常
		case 0x30: // 若 Broker 发来下行 PUBLISH QoS 1，回复 PUBACK 以保持会话干净
			qos := (ptype >> 1) & 0x03
			if qos == 1 && len(payload) >= 2 {
				tlen := int(binary.BigEndian.Uint16(payload[:2]))
				if len(payload) >= 2+tlen+2 {
					pid := payload[2+tlen : 2+tlen+2]
					c.writeMu.Lock()
					_, _ = conn.Write([]byte{0x40, 0x02, pid[0], pid[1]})
					c.writeMu.Unlock()
				}
			}
		}
		select {
		case <-done:
			return
		default:
		}
	}
}

func (c *MQTTClient) pingLoop(conn net.Conn, done chan struct{}) {
	interval := time.Duration(c.keepAliveSec) * time.Second / 2
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			c.writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
			_, err := conn.Write([]byte{0xC0, 0x00}) // PINGREQ
			_ = conn.SetWriteDeadline(time.Time{})
			c.writeMu.Unlock()
			if err != nil {
				c.dropConn(conn)
				return
			}
		}
	}
}

func encodeConnectPacket(clientID, username, password string, keepAlive uint16) []byte {
	var body bytes.Buffer
	// Protocol Name "MQTT" + Protocol Level 4 (3.1.1)
	body.Write(encodeMQTTString("MQTT"))
	body.WriteByte(0x04)

	var flags byte = 0x02 // Clean Session
	if username != "" {
		flags |= 0x80
		if password != "" {
			flags |= 0x40
		}
	}
	body.WriteByte(flags)
	_ = binary.Write(&body, binary.BigEndian, keepAlive)

	body.Write(encodeMQTTString(clientID))
	if username != "" {
		body.Write(encodeMQTTString(username))
		if password != "" {
			body.Write(encodeMQTTString(password))
		}
	}

	return wrapMQTTPacket(0x10, body.Bytes())
}

func encodePublishPacket(topic string, qos byte, packetID uint16, payload []byte) []byte {
	var body bytes.Buffer
	body.Write(encodeMQTTString(topic))
	if qos > 0 {
		_ = binary.Write(&body, binary.BigEndian, packetID)
	}
	body.Write(payload)

	header := byte(0x30) | ((qos & 0x03) << 1)
	return wrapMQTTPacket(header, body.Bytes())
}

func wrapMQTTPacket(header byte, body []byte) []byte {
	rem := encodeRemainingLength(len(body))
	out := make([]byte, 0, 1+len(rem)+len(body))
	out = append(out, header)
	out = append(out, rem...)
	out = append(out, body...)
	return out
}

func encodeMQTTString(s string) []byte {
	out := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(out[:2], uint16(len(s)))
	copy(out[2:], s)
	return out
}

func encodeRemainingLength(length int) []byte {
	var out []byte
	for {
		encodedByte := byte(length % 128)
		length /= 128
		if length > 0 {
			encodedByte |= 0x80
		}
		out = append(out, encodedByte)
		if length == 0 {
			break
		}
	}
	return out
}

func decodeRemainingLength(r io.ByteReader) (int, error) {
	multiplier := 1
	value := 0
	for i := 0; i < 4; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		value += int(b&0x7F) * multiplier
		if (b & 0x80) == 0 {
			return value, nil
		}
		multiplier *= 128
	}
	return 0, errors.New("MQTT Remaining Length 超过 4 字节上限")
}

func readPacket(br *bufio.Reader) (header byte, flags byte, payload []byte, err error) {
	b0, err := br.ReadByte()
	if err != nil {
		return 0, 0, nil, err
	}
	remLen, err := decodeRemainingLength(br)
	if err != nil {
		return 0, 0, nil, err
	}
	if remLen > 0 {
		payload = make([]byte, remLen)
		if _, err := io.ReadFull(br, payload); err != nil {
			return 0, 0, nil, err
		}
	}
	return b0, b0 & 0x0F, payload, nil
}

func connackReason(rc byte) string {
	switch rc {
	case 1:
		return "unacceptable protocol version"
	case 2:
		return "identifier rejected"
	case 3:
		return "server unavailable"
	case 4:
		return "bad user name or password"
	case 5:
		return "not authorized"
	default:
		return "unknown error"
	}
}
