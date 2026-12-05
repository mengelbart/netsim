//go:build linux

package netsim

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"
)

const ecnMask = 0x3

// OOBConn wraps a PacketConn and exposes ECN through socket control messages
// (IP_TOS / IPV6_TCLASS), so that quic-go enables ECN on it. It also accepts
// UDP_SEGMENT (GSO) control messages on write.
type OOBConn struct {
	*PacketConn
	remapECT0 atomic.Bool
}

// NewOOBConn wraps pc in an OOBConn.
func NewOOBConn(pc *PacketConn) *OOBConn {
	return &OOBConn{PacketConn: pc}
}

// SetRemapECT0 makes the conn send ECT(0) as ECT(1) and report received
// ECT(1) as ECT(0).
func (c *OOBConn) SetRemapECT0(on bool) {
	c.remapECT0.Store(on)
}

// SyscallConn returns a syscall.RawConn whose methods do nothing.
func (c *OOBConn) SyscallConn() (syscall.RawConn, error) {
	return noopRawConn{}, nil
}

// SetReadBuffer does nothing.
func (c *OOBConn) SetReadBuffer(int) error { return nil }

// SetWriteBuffer does nothing.
func (c *OOBConn) SetWriteBuffer(int) error { return nil }

// ReadMsgUDP reads one packet into b and its ECN codepoint as a control
// message into oob.
func (c *OOBConn) ReadMsgUDP(b, oob []byte) (n, oobn, flags int, addr *net.UDPAddr, err error) {
	pkt, err := c.readPacket()
	if err != nil {
		return 0, 0, 0, nil, err
	}
	return c.fillMsg(pkt, b, oob)
}

// ReadBatch reads at least one packet, blocking until one is available, and
// fills further messages with packets that are already queued. Each message
// uses only its first buffer.
func (c *OOBConn) ReadBatch(ms []ipv4.Message, _ int) (int, error) {
	if len(ms) == 0 {
		return 0, nil
	}
	pkt, err := c.readPacket()
	if err != nil {
		return 0, err
	}
	i := 0
	for {
		if err := c.fillMessage(&ms[i], pkt); err != nil {
			return i, err
		}
		i++
		if i == len(ms) {
			return i, nil
		}
		var ok bool
		pkt, ok = c.tryReadPacket()
		if !ok {
			return i, nil
		}
	}
}

func (c *OOBConn) fillMessage(m *ipv4.Message, pkt packet) error {
	var b []byte
	if len(m.Buffers) > 0 {
		b = m.Buffers[0]
	}
	n, oobn, flags, addr, err := c.fillMsg(pkt, b, m.OOB)
	if err != nil {
		return err
	}
	m.N, m.NN, m.Flags, m.Addr = n, oobn, flags, addr
	return nil
}

func (c *OOBConn) fillMsg(pkt packet, b, oob []byte) (n, oobn, flags int, addr *net.UDPAddr, err error) {
	addr, ok := pkt.info.Src.(*net.UDPAddr)
	if !ok {
		return 0, 0, 0, nil, fmt.Errorf("unsupported source address type %T", pkt.info.Src)
	}
	n = copy(b, pkt.payload)
	if n < len(pkt.payload) {
		flags |= unix.MSG_TRUNC
	}
	ecn := pkt.info.ECN
	if ecn == ECNECT1 && c.remapECT0.Load() {
		ecn = ECNECT0
	}
	var cmsg []byte
	if addr.IP.To4() != nil {
		cmsg = appendCmsg(nil, unix.IPPROTO_IP, unix.IP_TOS, []byte{byte(ecn)})
	} else {
		body := binary.NativeEndian.AppendUint32(nil, uint32(ecn))
		cmsg = appendCmsg(nil, unix.IPPROTO_IPV6, unix.IPV6_TCLASS, body)
	}
	if len(cmsg) > len(oob) {
		flags |= unix.MSG_CTRUNC
	} else {
		oobn = copy(oob, cmsg)
	}
	return n, oobn, flags, addr, nil
}

// tryReadPacket returns a queued packet without blocking.
func (c *OOBConn) tryReadPacket() (packet, bool) {
	select {
	case pkt := <-c.queue:
		return pkt, true
	default:
		return packet{}, false
	}
}

// WriteMsgUDP sends b to addr. It reads the ECN codepoint from an IP_TOS or
// IPV6_TCLASS control message and splits b into several packets if oob
// contains a UDP_SEGMENT control message. If addr is nil, the conn's remote
// address is used.
func (c *OOBConn) WriteMsgUDP(b, oob []byte, addr *net.UDPAddr) (n, oobn int, err error) {
	c.lock.Lock()
	ecn := c.ecn
	c.lock.Unlock()

	segSize := 0
	data := oob
	for len(data) > 0 {
		hdr, body, rest, err := unix.ParseOneSocketControlMessage(data)
		if err != nil {
			return 0, 0, err
		}
		switch {
		case hdr.Level == unix.IPPROTO_IP && hdr.Type == unix.IP_TOS && len(body) >= 1:
			ecn = ECN(body[0] & ecnMask)
		case hdr.Level == unix.IPPROTO_IPV6 && hdr.Type == unix.IPV6_TCLASS && len(body) >= 4:
			ecn = ECN(binary.NativeEndian.Uint32(body) & ecnMask)
		case hdr.Level == unix.IPPROTO_UDP && hdr.Type == unix.UDP_SEGMENT && len(body) >= 2:
			segSize = int(binary.NativeEndian.Uint16(body))
		}
		data = rest
	}
	if ecn == ECNECT0 && c.remapECT0.Load() {
		ecn = ECNECT1
	}

	var dst net.Addr = addr
	if addr == nil {
		if c.remoteAddr == nil {
			return 0, 0, errors.New("no destination address")
		}
		dst = c.remoteAddr
	}

	if segSize <= 0 || segSize >= len(b) {
		if _, err := c.WriteToECN(b, dst, ecn); err != nil {
			return 0, 0, err
		}
		return len(b), len(oob), nil
	}
	for n < len(b) {
		end := min(n+segSize, len(b))
		if _, err := c.WriteToECN(b[n:end], dst, ecn); err != nil {
			return n, 0, err
		}
		n = end
	}
	return n, len(oob), nil
}

// appendCmsg appends a socket control message with the given level, type and
// body to b.
func appendCmsg(b []byte, level, typ int32, body []byte) []byte {
	start := len(b)
	b = append(b, make([]byte, unix.CmsgSpace(len(body)))...)
	h := (*unix.Cmsghdr)(unsafe.Pointer(&b[start]))
	h.Level = level
	h.Type = typ
	h.SetLen(unix.CmsgLen(len(body)))
	copy(b[start+unix.CmsgLen(0):], body)
	return b
}

type noopRawConn struct{}

func (noopRawConn) Control(func(fd uintptr)) error           { return nil }
func (noopRawConn) Read(func(fd uintptr) (done bool)) error  { return nil }
func (noopRawConn) Write(func(fd uintptr) (done bool)) error { return nil }
