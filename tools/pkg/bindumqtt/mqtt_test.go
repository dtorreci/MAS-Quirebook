package bindumqtt

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

func TestRemainingLengthRoundTrip(t *testing.T) {
	cases := []int{0, 1, 127, 128, 16383, 16384, 2097151}
	for _, n := range cases {
		var buf bytes.Buffer
		writeRemainingLength(&buf, n)
		got, err := readRemainingLength(bufio.NewReader(&buf))
		if err != nil || got != n {
			t.Fatalf("roundtrip(%d) = %d, err=%v", n, got, err)
		}
	}
}

func TestConnectAndPublishQoS1WireProtocol(t *testing.T) {
	cConn, sConn := net.Pipe()
	defer cConn.Close()
	defer sConn.Close()

	done := make(chan error, 1)
	go func() {
		r := bufio.NewReader(sConn)
		// Read CONNECT
		hdr, err := r.ReadByte()
		if err != nil || hdr != 0x10 {
			done <- err
			return
		}
		rem, _ := readRemainingLength(r)
		body := make([]byte, rem)
		_, _ = r.Read(body)
		// Reply CONNACK OK
		_, _ = sConn.Write([]byte{0x20, 0x02, 0x00, 0x00})

		// Read PUBLISH QoS 1
		hdr, err = r.ReadByte()
		if err != nil || hdr != 0x32 {
			done <- err
			return
		}
		rem, _ = readRemainingLength(r)
		pBody := make([]byte, rem)
		_, _ = r.Read(pBody)
		tLen := int(binary.BigEndian.Uint16(pBody[:2]))
		pktID := binary.BigEndian.Uint16(pBody[2+tLen : 4+tLen])
		// Reply PUBACK
		ack := []byte{0x40, 0x02, byte(pktID >> 8), byte(pktID)}
		_, _ = sConn.Write(ack)
		done <- nil
	}()

	client := &Client{
		conn:   cConn,
		r:      bufio.NewReader(cConn),
		nextID: 1,
		to:     2 * time.Second,
	}
	if err := client.connect("test-cli", "alice", "Secret1234"); err != nil {
		t.Fatalf("connect failed: %v", err)
	}
	if err := client.PublishQoS1("bindu/in", []byte(`{"$type":"RawSessionDelta"}`)); err != nil {
		t.Fatalf("publish failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("server error: %v", err)
	}
}
