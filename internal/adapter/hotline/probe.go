// Package hotline is the Hotline adapter for the tracker service. It
// speaks the Hotline wire protocols: HTRK listing and registration are
// handled by the registry, and this package holds the liveness probe
// (TRTP hello plus guest login) and the BigRedH HTTP JSON source. The
// core never parses wire bytes; the adapter does.
package hotline

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// ProbeNickname is the guest nickname the liveness probe logs in with.
const ProbeNickname = "htln-trk"

// ProbeIcon is the guest icon the liveness probe logs in with.
const ProbeIcon = 191

// Probe checks whether a Hotline server answers at host:port. It opens
// TCP, sends a TRTP hello, then attempts a guest login (tran 107). Any
// well-formed transaction reply proves the server is alive, even a
// login refusal, because the server answered. A dial failure, a bad
// hello reply, or a read timeout means the server did not answer.
// The whole probe is bounded by timeout.
func Probe(host string, port uint16, timeout time.Duration) (bool, error) {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return false, err
	}

	hello := []byte("TRTPHOTL")
	hello = binary.BigEndian.AppendUint16(hello, 1)
	hello = binary.BigEndian.AppendUint16(hello, 2)
	if _, err := conn.Write(hello); err != nil {
		return false, err
	}

	resp := make([]byte, 8)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return false, err
	}
	if string(resp[0:4]) != "TRTP" || binary.BigEndian.Uint32(resp[4:8]) != 0 {
		return false, errors.New("hotline: server refused the handshake")
	}

	login := buildLoginTran(ProbeNickname, ProbeIcon)
	if _, err := conn.Write(login); err != nil {
		return false, err
	}

	// Read one transaction back. The server replies to the login, then
	// sends the agreement and user list. Any well-formed transaction
	// proves liveness; we do not need to parse its fields.
	hdr := make([]byte, 22)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return false, err
	}
	total := binary.BigEndian.Uint32(hdr[12:16])
	if total < 2 || total > 16<<20 {
		return false, fmt.Errorf("hotline: bad transaction size %d", total)
	}
	body := make([]byte, total-2)
	if _, err := io.ReadFull(conn, body); err != nil {
		return false, err
	}
	return true, nil
}

// buildLoginTran encodes a Hotline login transaction (tran 107).
// Header is 22 bytes: flags(1), isReply(1), type(2), id(4), error(4),
// totalSize(4), dataSize(4), paramCount(2), all big endian. totalSize
// counts the field bytes plus the 2 paramCount bytes. Fields are
// type(2), size(2), data. Login and password are obfuscated by
// replacing each byte with 255 minus the byte.
func buildLoginTran(nickname string, icon uint16) []byte {
	var fields []byte
	fields = appendField(fields, 102, []byte(nickname))
	fields = appendField(fields, 104, []byte{byte(icon >> 8), byte(icon)})
	fields = appendField(fields, 105, obfuscate(""))
	fields = appendField(fields, 106, obfuscate(""))

	total := uint32(len(fields) + 2)
	out := make([]byte, 0, 22+len(fields))
	hdr := make([]byte, 22)
	binary.BigEndian.PutUint16(hdr[2:4], 107)
	binary.BigEndian.PutUint32(hdr[4:8], 1)
	binary.BigEndian.PutUint32(hdr[12:16], total)
	binary.BigEndian.PutUint32(hdr[16:20], total)
	binary.BigEndian.PutUint16(hdr[20:22], 4)
	out = append(out, hdr...)
	out = append(out, fields...)
	return out
}

func appendField(dst []byte, typ uint16, data []byte) []byte {
	var hdr [4]byte
	binary.BigEndian.PutUint16(hdr[0:2], typ)
	binary.BigEndian.PutUint16(hdr[2:4], uint16(len(data)))
	dst = append(dst, hdr[:]...)
	dst = append(dst, data...)
	return dst
}

func obfuscate(s string) []byte {
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		out[i] = 255 - s[i]
	}
	return out
}
