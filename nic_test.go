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
