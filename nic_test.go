package netsim

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNICDialPicksFreePort(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)

	const freePort uint16 = 40000
	existing := map[uint16]*packetConn{}
	for p := 1024; p <= 65535; p++ {
		if uint16(p) == freePort {
			continue
		}
		pc := &packetConn{}
		existing[uint16(p)] = pc
		nic.conns[uint16(p)] = pc
	}

	pc, err := nic.Dial("udp", "10.0.0.2:4242")
	assert.NoError(t, err)
	assert.Equal(t, int(freePort), pc.LocalAddr().(*net.UDPAddr).Port)
	assert.Same(t, pc, nic.conns[freePort])
	assert.Len(t, nic.conns, 65536-1024)
	for p, c := range existing {
		assert.Same(t, c, nic.conns[p])
	}
}

func TestNICDialNoFreePort(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)
	for p := minEphemeralPort; p <= maxEphemeralPort; p++ {
		nic.conns[uint16(p)] = &packetConn{}
	}

	_, err := nic.Dial("udp", "10.0.0.2:4242")
	assert.ErrorIs(t, err, errNoFreePort)
	assert.Len(t, nic.conns, maxEphemeralPort-minEphemeralPort+1)
}

func TestNICPortReusableAfterClose(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)

	pc, err := nic.ListenPacket("udp", "10.0.0.1:4242")
	assert.NoError(t, err)
	_, err = nic.ListenPacket("udp", "10.0.0.1:4242")
	assert.Error(t, err)

	assert.NoError(t, pc.Close())
	assert.NotContains(t, nic.conns, uint16(4242))

	pc2, err := nic.ListenPacket("udp", "10.0.0.1:4242")
	assert.NoError(t, err)
	assert.NotSame(t, pc, pc2)

	assert.NoError(t, pc.Close())
	assert.Same(t, pc2, nic.conns[4242])
}

func TestNICDialReleasesPortOnClose(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)

	pc, err := nic.Dial("udp", "10.0.0.2:4242")
	assert.NoError(t, err)
	assert.Len(t, nic.conns, 1)
	assert.NoError(t, pc.Close())
	assert.Empty(t, nic.conns)
}

func TestNICWriteToClosedPortUnreachable(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)

	pc, err := nic.ListenPacket("udp", "10.0.0.1:4242")
	assert.NoError(t, err)
	assert.NoError(t, pc.Close())
	_, err = nic.write([]byte("x"), PacketInfo{Dst: &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 4242}})
	assert.Error(t, err)
}
