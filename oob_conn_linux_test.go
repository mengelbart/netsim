//go:build linux

package netsim

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"
)

var allECN = []ECN{ECNNonECT, ECNECT1, ECNECT0, ECNCE}

func newOOBPair(t *testing.T, a, b string) (*OOBConn, *OOBConn) {
	t.Helper()
	n := NewNet([]Node{}, []Node{})
	t.Cleanup(func() { n.Close() })
	aAddr := netip.MustParseAddrPort(a)
	bAddr := netip.MustParseAddrPort(b)
	sender, err := n.NIC(LeftLocation, aAddr.Addr()).Dial("udp", b)
	require.NoError(t, err)
	receiver, err := n.NIC(RightLocation, bAddr.Addr()).ListenPacket("udp", b)
	require.NoError(t, err)
	return NewOOBConn(sender), NewOOBConn(receiver)
}

func ecnCmsg(t *testing.T, ipv6 bool, ecn ECN) []byte {
	t.Helper()
	if ipv6 {
		return appendCmsg(nil, unix.IPPROTO_IPV6, unix.IPV6_TCLASS, binary.NativeEndian.AppendUint32(nil, uint32(ecn)))
	}
	return appendCmsg(nil, unix.IPPROTO_IP, unix.IP_TOS, []byte{byte(ecn)})
}

func parseECNCmsg(t *testing.T, oob []byte) ECN {
	t.Helper()
	hdr, body, rest, err := unix.ParseOneSocketControlMessage(oob)
	require.NoError(t, err)
	assert.Empty(t, rest)
	switch {
	case hdr.Level == unix.IPPROTO_IP && hdr.Type == unix.IP_TOS:
		require.Len(t, body, 1)
		return ECN(body[0] & ecnMask)
	case hdr.Level == unix.IPPROTO_IPV6 && hdr.Type == unix.IPV6_TCLASS:
		require.Len(t, body, 4)
		return ECN(binary.NativeEndian.Uint32(body) & ecnMask)
	}
	t.Fatalf("unexpected cmsg level=%d type=%d", hdr.Level, hdr.Type)
	return 0
}

func TestOOBConnWriteMsgUDPECN(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b string
		ipv6 bool
	}{
		{name: "ipv4", a: "10.0.0.1:0", b: "10.0.0.2:8080"},
		{name: "ipv6", a: "[fd00::1]:0", b: "[fd00::2]:8080", ipv6: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender, receiver := newOOBPair(t, tc.a, tc.b)
			dst := sender.RemoteAddr().(*net.UDPAddr)
			buf := make([]byte, 1500)
			for _, ecn := range allECN {
				oob := ecnCmsg(t, tc.ipv6, ecn)
				n, oobn, err := sender.WriteMsgUDP([]byte("hello"), oob, dst)
				require.NoError(t, err)
				assert.Equal(t, 5, n)
				assert.Equal(t, len(oob), oobn)

				n, addr, got, err := receiver.ReadFromECN(buf)
				require.NoError(t, err)
				assert.Equal(t, "hello", string(buf[:n]))
				assert.Equal(t, sender.LocalAddr(), addr)
				assert.Equal(t, ecn, got)
			}
		})
	}
}

func TestOOBConnWriteMsgUDPSegments(t *testing.T) {
	sender, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	dst := sender.RemoteAddr().(*net.UDPAddr)

	b := make([]byte, 25)
	for i := range b {
		b[i] = byte(i)
	}
	oob := appendCmsg(nil, unix.IPPROTO_UDP, unix.UDP_SEGMENT, binary.NativeEndian.AppendUint16(nil, 10))
	oob = append(oob, ecnCmsg(t, false, ECNECT0)...)
	n, oobn, err := sender.WriteMsgUDP(b, oob, dst)
	require.NoError(t, err)
	assert.Equal(t, len(b), n)
	assert.Equal(t, len(oob), oobn)

	buf := make([]byte, 1500)
	for _, want := range [][]byte{b[0:10], b[10:20], b[20:25]} {
		n, _, ecn, err := receiver.ReadFromECN(buf)
		require.NoError(t, err)
		assert.Equal(t, want, buf[:n])
		assert.Equal(t, ECNECT0, ecn)
	}
	_, ok := receiver.tryReadPacket()
	assert.False(t, ok)
}

func TestOOBConnWriteMsgUDPDefaultECN(t *testing.T) {
	sender, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	sender.SetECN(ECNCE)
	_, _, err := sender.WriteMsgUDP([]byte("x"), nil, nil)
	require.NoError(t, err)
	_, _, ecn, err := receiver.ReadFromECN(make([]byte, 10))
	require.NoError(t, err)
	assert.Equal(t, ECNCE, ecn)
}

func TestOOBConnReadMsgUDP(t *testing.T) {
	for _, tc := range []struct {
		name string
		a, b string
	}{
		{name: "ipv4", a: "10.0.0.1:0", b: "10.0.0.2:8080"},
		{name: "ipv6", a: "[fd00::1]:0", b: "[fd00::2]:8080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sender, receiver := newOOBPair(t, tc.a, tc.b)
			buf := make([]byte, 1500)
			oob := make([]byte, 64)
			for _, ecn := range allECN {
				_, err := sender.WriteToECN([]byte("hello"), sender.RemoteAddr(), ecn)
				require.NoError(t, err)
				n, oobn, flags, addr, err := receiver.ReadMsgUDP(buf, oob)
				require.NoError(t, err)
				assert.Equal(t, "hello", string(buf[:n]))
				assert.Equal(t, sender.LocalAddr(), addr)
				assert.Zero(t, flags)
				assert.Equal(t, ecn, parseECNCmsg(t, oob[:oobn]))
			}
		})
	}
}

func TestOOBConnReadMsgUDPTruncated(t *testing.T) {
	sender, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	_, err := sender.WriteToECN([]byte("hello"), sender.RemoteAddr(), ECNECT0)
	require.NoError(t, err)
	n, oobn, flags, _, err := receiver.ReadMsgUDP(make([]byte, 2), make([]byte, 1))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Zero(t, oobn)
	assert.NotZero(t, flags&unix.MSG_CTRUNC)
	assert.NotZero(t, flags&unix.MSG_TRUNC)
}

func newBatch(n int) []ipv4.Message {
	ms := make([]ipv4.Message, n)
	for i := range ms {
		ms[i].Buffers = [][]byte{make([]byte, 1500)}
		ms[i].OOB = make([]byte, 64)
	}
	return ms
}

func TestOOBConnReadBatch(t *testing.T) {
	sender, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	for _, ecn := range allECN {
		_, err := sender.WriteToECN([]byte{byte(ecn)}, sender.RemoteAddr(), ecn)
		require.NoError(t, err)
	}
	ms := newBatch(3)
	n, err := receiver.ReadBatch(ms, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	n2, err := receiver.ReadBatch(ms[n:], 0)
	require.NoError(t, err)
	assert.Zero(t, n2)

	ms = append(ms[:3], newBatch(1)...)
	n, err = receiver.ReadBatch(ms[3:], 0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	for i, ecn := range allECN {
		m := ms[i]
		assert.Equal(t, []byte{byte(ecn)}, m.Buffers[0][:m.N])
		assert.Equal(t, sender.LocalAddr(), m.Addr)
		assert.Equal(t, ecn, parseECNCmsg(t, m.OOB[:m.NN]))
	}
}

func TestOOBConnRemap(t *testing.T) {
	sender, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	sender.SetRemapECT0(true)
	receiver.SetRemapECT0(true)
	dst := sender.RemoteAddr().(*net.UDPAddr)

	sent := map[ECN]ECN{ECNNonECT: ECNNonECT, ECNECT0: ECNECT1, ECNCE: ECNCE}
	for in, wire := range sent {
		_, _, err := sender.WriteMsgUDP([]byte("x"), ecnCmsg(t, false, in), dst)
		require.NoError(t, err)
		_, _, got, err := receiver.ReadFromECN(make([]byte, 10))
		require.NoError(t, err)
		assert.Equal(t, wire, got, "sent %v", in)
	}

	received := map[ECN]ECN{ECNNonECT: ECNNonECT, ECNECT1: ECNECT0, ECNECT0: ECNECT0, ECNCE: ECNCE}
	oob := make([]byte, 64)
	for wire, want := range received {
		_, err := sender.WriteToECN([]byte("x"), dst, wire)
		require.NoError(t, err)
		_, oobn, _, _, err := receiver.ReadMsgUDP(make([]byte, 10), oob)
		require.NoError(t, err)
		assert.Equal(t, want, parseECNCmsg(t, oob[:oobn]), "received %v", wire)
	}
}

func TestOOBConnReadBatchClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
		errCh := make(chan error, 1)
		go func() {
			_, err := receiver.ReadBatch(newBatch(1), 0)
			errCh <- err
		}()
		synctest.Wait()
		require.NoError(t, receiver.Close())
		assert.ErrorIs(t, <-errCh, net.ErrClosed)
	})
}

func TestOOBConnReadBatchDeadline(t *testing.T) {
	_, receiver := newOOBPair(t, "10.0.0.1:0", "10.0.0.2:8080")
	require.NoError(t, receiver.SetReadDeadline(time.Now().Add(-time.Second)))
	_, err := receiver.ReadBatch(newBatch(1), 0)
	assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
}
