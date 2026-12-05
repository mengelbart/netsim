package netsim

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
)

type NIC struct {
	address netip.Addr
	writer  PacketWriter

	lock  sync.RWMutex
	conns map[uint16]*PacketConn
}

func NewNIC(address netip.Addr, writer PacketWriter) *NIC {
	return &NIC{
		address: address,
		writer:  writer,
		conns:   map[uint16]*PacketConn{},
	}
}

// ListenPacket returns a conn bound to address, which must use the NIC's
// address. Port 0 selects a free ephemeral port. network must be "udp",
// "udp4" or "udp6" and match the address family.
func (n *NIC) ListenPacket(network string, address string) (*PacketConn, error) {
	localAddrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	if err := checkNetwork(network, localAddrPort.Addr()); err != nil {
		return nil, err
	}
	if localAddrPort.Addr() != n.address {
		return nil, fmt.Errorf("invalid address: %v != %v", localAddrPort.Addr(), n.address)
	}

	n.lock.Lock()
	defer n.lock.Unlock()
	port := localAddrPort.Port()
	if port == 0 {
		port, err = n.ephemeralPortLocked()
		if err != nil {
			return nil, err
		}
	} else if _, ok := n.conns[port]; ok {
		return nil, errors.New("port already in use")
	}
	local := net.UDPAddrFromAddrPort(netip.AddrPortFrom(n.address, port))
	pc := newPacketConn(n.writer, local, nil)
	n.addConnLocked(port, pc)
	return pc, nil
}

// Dial returns a conn bound to a free ephemeral port of the NIC with address
// as its remote address. network must be "udp", "udp4" or "udp6" and match
// the address families of the NIC and of address.
func (n *NIC) Dial(network, address string) (*PacketConn, error) {
	remoteAddrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	if err := checkNetwork(network, n.address); err != nil {
		return nil, err
	}
	if err := checkNetwork(network, remoteAddrPort.Addr()); err != nil {
		return nil, err
	}
	n.lock.Lock()
	defer n.lock.Unlock()
	localPort, err := n.ephemeralPortLocked()
	if err != nil {
		return nil, err
	}
	localAddrPort := netip.AddrPortFrom(n.address, localPort)
	pc := newPacketConn(n.writer, net.UDPAddrFromAddrPort(localAddrPort), net.UDPAddrFromAddrPort(remoteAddrPort))
	n.addConnLocked(localPort, pc)
	return pc, nil
}

func checkNetwork(network string, addr netip.Addr) error {
	switch network {
	case "udp":
		return nil
	case "udp4":
		if addr.Is4() {
			return nil
		}
	case "udp6":
		if addr.Is6() {
			return nil
		}
	default:
		return net.UnknownNetworkError(network)
	}
	return fmt.Errorf("address %v does not match network %v", addr, network)
}

const (
	minEphemeralPort = 1024
	maxEphemeralPort = 65535
)

var errNoFreePort = errors.New("no free port")

// ephemeralPortLocked returns a free port in [minEphemeralPort,
// maxEphemeralPort], scanning linearly from a random start.
func (n *NIC) ephemeralPortLocked() (uint16, error) {
	const count = maxEphemeralPort - minEphemeralPort + 1
	start := rand.IntN(count)
	for i := range count {
		port := uint16(minEphemeralPort + (start+i)%count)
		if _, ok := n.conns[port]; !ok {
			return port, nil
		}
	}
	return 0, errNoFreePort
}

func (n *NIC) addConnLocked(port uint16, pc *PacketConn) {
	pc.onClose = func() {
		n.lock.Lock()
		defer n.lock.Unlock()
		if n.conns[port] == pc {
			delete(n.conns, port)
		}
	}
	n.conns[port] = pc
}

// Close closes all conns of the NIC.
func (n *NIC) Close() error {
	n.lock.RLock()
	conns := slices.Collect(maps.Values(n.conns))
	n.lock.RUnlock()
	var err error
	for _, c := range conns {
		err = errors.Join(err, c.Close())
	}
	return err
}

func (n *NIC) write(b []byte, i PacketInfo) (int, error) {
	var port uint16
	switch dst := i.Dst.(type) {
	// case *net.IPAddr:
	// case *net.IPNet:
	// case *net.TCPAddr:
	case *net.UDPAddr:
		port = dst.AddrPort().Port()
	// case *net.UnixAddr:
	default:
		return 0, fmt.Errorf("unexpected net.Addr: %#v", dst)
	}
	n.lock.RLock()
	conn, ok := n.conns[port]
	n.lock.RUnlock()
	if !ok {
		return 0, fmt.Errorf("unreachable: unknown port: %v", port)
	}
	return conn.write(b, i), nil
}
