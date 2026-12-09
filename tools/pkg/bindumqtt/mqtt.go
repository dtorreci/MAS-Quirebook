// Package bindumqtt provides a zero-dependency pure-Go MQTT 3.1.1 over TLS client
// strictly for publishing validated Bindu SEPN envelopes to topic "bindu/in"
// via Bindu's official mqtt_integration listener (TLS + RBAC).
package bindumqtt

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// Config configures a Bindu MQTT TLS publisher connection.
type Config struct {
	Addr       string        // e.g. "127.0.0.1:1885"
	Username   string        // Bindu access-control username (application or admin)
	Password   string        // Bindu access-control password
	ClientID   string        // MQTT client ID
	CAFile     string        // Optional path to Bindu Cluster Root CA (.crt)
	Insecure   bool          // Skip TLS verification (only for local loopback dev)
	Timeout    time.Duration // Dial & packet timeout (default 10s)
	ServerName string        // Optional TLS ServerName override
}

// Client is a short-lived synchronous MQTT 3.1.1 QoS 1 publisher.
type Client struct {
	conn   net.Conn
	r      *bufio.Reader
	nextID uint16
	to     time.Duration
}

// Dial connects to Bindu's TLS MQTT listener and completes CONNECT/CONNACK.
func Dial(cfg Config) (*Client, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("bindumqtt: Addr is required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.ClientID == "" {
		cfg.ClientID = fmt.Sprintf("quirebook-gw-%d", time.Now().UnixNano()%1000000)
	}

	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.Insecure, //nolint:gosec // explicit opt-in for loopback/dev
		ServerName:         cfg.ServerName,
	}
	if cfg.CAFile != "" {
		pemBytes, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("bindumqtt: read CA file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("bindumqtt: invalid PEM in CA file %s", cfg.CAFile)
		}
		tlsCfg.RootCAs = pool
		tlsCfg.InsecureSkipVerify = false
	}

	dialer := &net.Dialer{Timeout: cfg.Timeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", cfg.Addr, tlsCfg)
	if err != nil {
		return nil, fmt.Errorf("bindumqtt: tls dial %s: %w", cfg.Addr, err)
	}

	c := &Client{
		conn:   conn,
		r:      bufio.NewReaderSize(conn, 8192),
		nextID: 1,
		to:     cfg.Timeout,
	}
	if err := c.connect(cfg.ClientID, cfg.Username, cfg.Password); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

// PublishQoS1 publishes payload to topic with QoS 1 and waits for PUBACK.
func (c *Client) PublishQoS1(topic string, payload []byte) error {
	if err := c.conn.SetDeadline(time.Now().Add(c.to)); err != nil {
		return err
	}
	pktID := c.nextID
	c.nextID++
	if c.nextID == 0 {
		c.nextID = 1
	}

	var body bytes.Buffer
	writeMQTTString(&body, topic)
	_ = binary.Write(&body, binary.BigEndian, pktID)
	body.Write(payload)

	var pkt bytes.Buffer
	pkt.WriteByte(0x32) // PUBLISH, DUP=0, QoS=1, RETAIN=0
	writeRemainingLength(&pkt, body.Len())
	pkt.Write(body.Bytes())

	if _, err := c.conn.Write(pkt.Bytes()); err != nil {
		return fmt.Errorf("bindumqtt: write PUBLISH: %w", err)
	}

	// Wait for matching PUBACK (0x40)
	for {
		hdr, data, err := c.readPacket()
		if err != nil {
			return fmt.Errorf("bindumqtt: read PUBACK: %w", err)
		}
		pktType := hdr >> 4
		if pktType == 4 { // PUBACK
			if len(data) < 2 {
				return fmt.Errorf("bindumqtt: malformed PUBACK")
			}
			gotID := binary.BigEndian.Uint16(data[:2])
			if gotID == pktID {
				return nil
			}
		}
		// Ignore unrelated packets (e.g. PINGRESP) and keep waiting until deadline
	}
}

// Close sends DISCONNECT and closes the TLS socket.
func (c *Client) Close() error {
	_ = c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = c.conn.Write([]byte{0xE0, 0x00})
	return c.conn.Close()
}

func (c *Client) connect(clientID, username, password string) error {
	if err := c.conn.SetDeadline(time.Now().Add(c.to)); err != nil {
		return err
	}
	var body bytes.Buffer
	// Variable header: MQTT v3.1.1
	writeMQTTString(&body, "MQTT")
	body.WriteByte(0x04) // Protocol level 4 (MQTT 3.1.1)
	var flags byte = 0x02 // Clean Session
	if username != "" {
		flags |= 0x80
	}
	if password != "" {
		flags |= 0x40
	}
	body.WriteByte(flags)
	_ = binary.Write(&body, binary.BigEndian, uint16(30)) // KeepAlive 30s

	// Payload
	writeMQTTString(&body, clientID)
	if username != "" {
		writeMQTTString(&body, username)
	}
	if password != "" {
		writeMQTTString(&body, password)
	}

	var pkt bytes.Buffer
	pkt.WriteByte(0x10) // CONNECT
	writeRemainingLength(&pkt, body.Len())
	pkt.Write(body.Bytes())

	if _, err := c.conn.Write(pkt.Bytes()); err != nil {
		return fmt.Errorf("bindumqtt: write CONNECT: %w", err)
	}

	hdr, data, err := c.readPacket()
	if err != nil {
		return fmt.Errorf("bindumqtt: read CONNACK: %w", err)
	}
	if hdr>>4 != 2 || len(data) < 2 {
		return fmt.Errorf("bindumqtt: expected CONNACK, got packet type %d", hdr>>4)
	}
	rc := data[1]
	if rc != 0 {
		return fmt.Errorf("bindumqtt: CONNACK rejected (code %d: %s)", rc, connackReason(rc))
	}
	return nil
}

func (c *Client) readPacket() (byte, []byte, error) {
	hdr, err := c.r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	remLen, err := readRemainingLength(c.r)
	if err != nil {
		return 0, nil, err
	}
	if remLen > 4*1024*1024 {
		return 0, nil, fmt.Errorf("packet too large: %d", remLen)
	}
	data := make([]byte, remLen)
	if _, err := io.ReadFull(c.r, data); err != nil {
		return 0, nil, err
	}
	return hdr, data, nil
}

func writeMQTTString(w *bytes.Buffer, s string) {
	_ = binary.Write(w, binary.BigEndian, uint16(len(s)))
	w.WriteString(s)
}

func writeRemainingLength(w *bytes.Buffer, n int) {
	for {
		encoded := byte(n % 128)
		n /= 128
		if n > 0 {
			encoded |= 0x80
		}
		w.WriteByte(encoded)
		if n == 0 {
			break
		}
	}
}

func readRemainingLength(r *bufio.Reader) (int, error) {
	mult := 1
	val := 0
	for i := 0; i < 4; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		val += int(b&0x7F) * mult
		if b&0x80 == 0 {
			return val, nil
		}
		mult *= 128
	}
	return 0, fmt.Errorf("malformed MQTT remaining length")
}

func connackReason(code byte) string {
	switch code {
	case 1:
		return "unacceptable protocol version"
	case 2:
		return "identifier rejected"
	case 3:
		return "server unavailable"
	case 4:
		return "bad username or password"
	case 5:
		return "not authorized"
	default:
		return "unknown error"
	}
}
