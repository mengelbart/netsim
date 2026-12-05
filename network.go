package netsim

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"time"
)

type location bool

const (
	LeftLocation  location = true
	RightLocation location = false
)

type Net struct {
	nicsLock     sync.RWMutex
	leftNICs     map[netip.Addr]*NIC
	rightNICs    map[netip.Addr]*NIC
	forwardPath  *Path
	backwardPath *Path
	forward      PacketWriter
	backward     PacketWriter
}

func NewNet(forward, backward []Node) *Net {
	net := &Net{
		nicsLock:     sync.RWMutex{},
		leftNICs:     map[netip.Addr]*NIC{},
		rightNICs:    map[netip.Addr]*NIC{},
		forwardPath:  NewPath(forward),
		backwardPath: NewPath(backward),
		forward:      nil,
		backward:     nil,
	}
	net.forward = net.forwardPath.Connect(net.packetWriter(RightLocation))
	net.backward = net.backwardPath.Connect(net.packetWriter(LeftLocation))
	return net
}

// Close closes all NICs and the nodes of both paths.
func (n *Net) Close() error {
	n.nicsLock.RLock()
	nics := slices.Collect(maps.Values(n.leftNICs))
	nics = slices.AppendSeq(nics, maps.Values(n.rightNICs))
	n.nicsLock.RUnlock()
	var err error
	for _, nic := range nics {
		err = errors.Join(err, nic.Close())
	}
	return errors.Join(
		err,
		n.forwardPath.Close(),
		n.backwardPath.Close(),
	)
}

// NIC returns the NIC with the given address at loc, creating it if it does
// not exist yet.
func (n *Net) NIC(loc location, address netip.Addr) *NIC {
	n.nicsLock.Lock()
	defer n.nicsLock.Unlock()
	nics, writer := n.leftNICs, n.forward
	if loc == RightLocation {
		nics, writer = n.rightNICs, n.backward
	}
	if nic, ok := nics[address]; ok {
		return nic
	}
	nic := NewNIC(address, writer)
	nics[address] = nic
	return nic
}

func (n *Net) packetWriter(loc location) PacketWriter {
	return PacketWriterFunc(func(b []byte, a PacketInfo) (int, error) {
		var addr netip.Addr
		switch dst := a.Dst.(type) {
		// case *net.IPAddr:
		// case *net.IPNet:
		// case *net.TCPAddr:
		case *net.UDPAddr:
			addr = dst.AddrPort().Addr()
		// case *net.UnixAddr:
		default:
			return 0, fmt.Errorf("unexpected net.Addr: %#v", dst)
		}
		n.nicsLock.RLock()
		var nic *NIC
		var ok bool
		switch loc {
		case LeftLocation:
			nic, ok = n.leftNICs[addr]
		case RightLocation:
			nic, ok = n.rightNICs[addr]
		}
		n.nicsLock.RUnlock()
		if !ok {
			return 0, fmt.Errorf("unreachable: unknown address: %v", addr)
		}
		return nic.write(b, a)
	})
}

func (n *Net) WriteTcLogForwardPath(filePath string, duration time.Duration) error {
	now := time.Now()

	startTc := newTcLogEntry(n.forwardPath, now, duration)
	endTc := newTcLogEntry(n.forwardPath, now.Add(duration), 0)

	startBuf, err := json.Marshal(startTc)
	if err != nil {
		return err
	}
	endBuf, err := json.Marshal(endTc)
	if err != nil {
		return err
	}
	return os.WriteFile(filePath, append(append(startBuf, '\n'), endBuf...), 0o644)
}
