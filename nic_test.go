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
	existing := map[uint16]*PacketConn{}
	for p := 1024; p <= 65535; p++ {
		if uint16(p) == freePort {
			continue
		}
		pc := &PacketConn{}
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
		nic.conns[uint16(p)] = &PacketConn{}
	}

	_, err := nic.Dial("udp", "10.0.0.2:4242")
	assert.ErrorIs(t, err, errNoFreePort)
	assert.Len(t, nic.conns, maxEphemeralPort-minEphemeralPort+1)
}

func TestNICListenPacketPortZero(t *testing.T) {
	nic := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)

	pc, err := nic.ListenPacket("udp", "10.0.0.1:0")
	assert.NoError(t, err)
	port := pc.LocalAddr().(*net.UDPAddr).Port
	assert.GreaterOrEqual(t, port, minEphemeralPort)
	assert.Same(t, pc, nic.conns[uint16(port)])
	assert.NotContains(t, nic.conns, uint16(0))
}

func TestNICNetworkValidation(t *testing.T) {
	v4 := NewNIC(netip.MustParseAddr("10.0.0.1"), nil)
	v6 := NewNIC(netip.MustParseAddr("fd00::1"), nil)

	for _, network := range []string{"udp", "udp4"} {
		_, err := v4.ListenPacket(network, "10.0.0.1:0")
		assert.NoError(t, err, network)
		_, err = v4.Dial(network, "10.0.0.2:1")
		assert.NoError(t, err, network)
	}
	for _, network := range []string{"udp", "udp6"} {
		_, err := v6.ListenPacket(network, "[fd00::1]:0")
		assert.NoError(t, err, network)
		_, err = v6.Dial(network, "[fd00::2]:1")
		assert.NoError(t, err, network)
	}

	_, err := v4.ListenPacket("udp6", "10.0.0.1:0")
	assert.Error(t, err)
	_, err = v4.Dial("udp6", "10.0.0.2:1")
	assert.Error(t, err)
	_, err = v6.ListenPacket("udp4", "[fd00::1]:0")
	assert.Error(t, err)
	_, err = v4.Dial("udp4", "[fd00::2]:1")
	assert.Error(t, err)

	var unknown net.UnknownNetworkError
	_, err = v4.ListenPacket("tcp", "10.0.0.1:0")
	assert.ErrorAs(t, err, &unknown)
	_, err = v4.Dial("ip", "10.0.0.2:1")
	assert.ErrorAs(t, err, &unknown)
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
