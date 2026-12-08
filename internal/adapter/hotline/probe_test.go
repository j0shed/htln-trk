package hotline

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// fakeTRTPServer is a minimal Hotline server for probe tests: it answers
// the hello, reads the login transaction, and replies with an empty
// login reply.
func fakeTRTPServer(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				hello := make([]byte, 12)
				if _, err := io.ReadFull(c, hello); err != nil {
					return
				}
				if string(hello[0:8]) != "TRTPHOTL" {
					return
				}
				resp := []byte("TRTP")
				resp = binary.BigEndian.AppendUint32(resp, 0)
				if _, err := c.Write(resp); err != nil {
					return
				}
				hdr := make([]byte, 22)
				if _, err := io.ReadFull(c, hdr); err != nil {
					return
				}
				total := binary.BigEndian.Uint32(hdr[12:16])
				if total < 2 || total > 16<<20 {
					return
				}
				body := make([]byte, total-2)
				if _, err := io.ReadFull(c, body); err != nil {
					return
				}
				reply := make([]byte, 22)
				reply[1] = 1
				binary.BigEndian.PutUint16(reply[2:4], 107)
				binary.BigEndian.PutUint32(reply[4:8], 1)
				binary.BigEndian.PutUint32(reply[12:16], 2)
				binary.BigEndian.PutUint32(reply[16:20], 2)
				c.Write(reply)
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

func TestProbeLiveServer(t *testing.T) {
	addr, close := fakeTRTPServer(t)
	defer close()
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	var port uint16
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil {
		t.Fatal(err)
	}
	online, err := Probe(host, port, 5*time.Second)
	if err != nil {
		t.Fatalf("probe of a live server failed: %v", err)
	}
	if !online {
		t.Error("probe of a live server should report online")
	}
}

func TestProbeClosedPort(t *testing.T) {
	online, err := Probe("127.0.0.1", 1, 2*time.Second)
	if err == nil {
		t.Error("probe of a closed port should return an error")
	}
	if online {
		t.Error("probe of a closed port should report offline")
	}
}

func TestProbeGarbageServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				c.Write([]byte("GARBAGE!"))
			}(conn)
		}
	}()
	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var port uint16
	if _, err := fmt.Sscanf(portStr, "%d", &port); err != nil {
		t.Fatal(err)
	}
	online, err := Probe(host, port, 2*time.Second)
	if err == nil {
		t.Error("probe of a server sending garbage should return an error")
	}
	if online {
		t.Error("probe of a server sending garbage should report offline")
	}
}
