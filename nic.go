package netsim

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
)

type NIC struct {
	address netip.Addr
	writer  PacketWriter

	lock  sync.RWMutex
	conns map[uint16]*packetConn
}

func NewNIC(address netip.Addr, writer PacketWriter) *NIC {
	return &NIC{
		address: address,
		writer:  writer,
		conns:   map[uint16]*packetConn{},
	}
}

func (n *NIC) ListenPacket(network string, address string) (*packetConn, error) {
	localAddrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	if localAddrPort.Addr() != n.address {
		return nil, fmt.Errorf("invalid address: %v != %v", localAddrPort.Addr(), n.address)
	}
	local := net.UDPAddrFromAddrPort(localAddrPort)
	pc := newPacketConn(n.writer, local, nil)

	n.lock.Lock()
	defer n.lock.Unlock()
	if _, ok := n.conns[localAddrPort.Port()]; ok {
		return nil, errors.New("port already in use")
	}
	n.addConnLocked(localAddrPort.Port(), pc)
	return pc, nil
}

func (n *NIC) Dial(network, address string) (*packetConn, error) {
	remoteAddrPort, err := netip.ParseAddrPort(address)
	if err != nil {
		return nil, err
	}
	n.lock.Lock()
	defer n.lock.Unlock()
	var localPort uint16
	for {
		localPort = uint16(1024 + rand.IntN(65536-1024))
		if _, ok := n.conns[localPort]; !ok {
			break
		}
	}
	localAddrPort := netip.AddrPortFrom(n.address, localPort)
	pc := newPacketConn(n.writer, net.UDPAddrFromAddrPort(localAddrPort), net.UDPAddrFromAddrPort(remoteAddrPort))
	n.addConnLocked(localPort, pc)
	return pc, nil
}

func (n *NIC) addConnLocked(port uint16, pc *packetConn) {
	pc.onClose = func() {
		n.lock.Lock()
		defer n.lock.Unlock()
		if n.conns[port] == pc {
			delete(n.conns, port)
		}
	}
	n.conns[port] = pc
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
