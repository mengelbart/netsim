package netsim

import (
	"net"
	"os"
	"slices"
	"sync"
	"time"
)

var _ net.PacketConn = (*packetConn)(nil)
var _ net.Conn = (*packetConn)(nil)

type packetConn struct {
	lock sync.Mutex

	writer PacketWriter
	queue  chan packet

	localAddr  net.Addr
	remoteAddr net.Addr

	readDeadline    time.Time
	writeDeadline   time.Time
	readDeadlineSet chan struct{} // closed and replaced when readDeadline changes

	ecn ECN // codepoint for packets sent by WriteTo and Write

	closed   bool
	closedCh chan struct{}
	onClose  func() // called once by Close without holding lock
}

func newPacketConn(w PacketWriter, local, remote net.Addr) *packetConn {
	return &packetConn{
		lock:            sync.Mutex{},
		writer:          w,
		queue:           make(chan packet, 1000),
		localAddr:       local,
		remoteAddr:      remote,
		readDeadline:    time.Time{},
		readDeadlineSet: make(chan struct{}),
		closedCh:        make(chan struct{}),
	}
}

func (p *packetConn) write(b []byte, i PacketInfo) int {
	buf := make([]byte, len(b))
	n := copy(buf, b)
	select {
	case p.queue <- packet{
		payload: buf,
		info:    i,
	}:
	default:
	}
	return n
}

// Read implements net.Conn.
func (p *packetConn) Read(b []byte) (int, error) {
	n, _, err := p.ReadFrom(b)
	return n, err
}

// RemoteAddr implements net.Conn.
func (p *packetConn) RemoteAddr() net.Addr {
	return p.remoteAddr
}

// Write implements net.Conn.
func (p *packetConn) Write(b []byte) (n int, err error) {
	return p.WriteTo(b, p.remoteAddr)
}

// Close implements net.PacketConn.
func (p *packetConn) Close() error {
	p.lock.Lock()
	if p.closed {
		p.lock.Unlock()
		return nil
	}
	p.closed = true
	close(p.closedCh)
	p.lock.Unlock()
	if p.onClose != nil {
		p.onClose()
	}
	return nil
}

// LocalAddr implements net.PacketConn.
func (p *packetConn) LocalAddr() net.Addr {
	return p.localAddr
}

// ReadFrom implements net.PacketConn.
func (p *packetConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, addr, _, err := p.ReadFromECN(b)
	return n, addr, err
}

// ReadFromECN is like ReadFrom but also returns the ECN codepoint of the
// received packet.
func (p *packetConn) ReadFromECN(b []byte) (int, net.Addr, ECN, error) {
	pkt, err := p.readPacket()
	if err != nil {
		return 0, nil, ECNNonECT, err
	}
	n := copy(b, pkt.payload)
	return n, pkt.info.Src, pkt.info.ECN, nil
}

func (p *packetConn) readPacket() (packet, error) {
	for {
		p.lock.Lock()
		if p.closed {
			p.lock.Unlock()
			return packet{}, net.ErrClosed
		}
		deadline := p.readDeadline
		deadlineSet := p.readDeadlineSet
		p.lock.Unlock()

		var timeout <-chan time.Time
		var timer *time.Timer
		if !deadline.IsZero() {
			d := time.Until(deadline)
			if d <= 0 {
				return packet{}, os.ErrDeadlineExceeded
			}
			timer = time.NewTimer(d)
			timeout = timer.C
		}

		select {
		case pkt := <-p.queue:
			stopTimer(timer)
			return pkt, nil
		case <-p.closedCh:
			stopTimer(timer)
			return packet{}, net.ErrClosed
		case <-deadlineSet:
			stopTimer(timer)
		case <-timeout:
			return packet{}, os.ErrDeadlineExceeded
		}
	}
}

func stopTimer(t *time.Timer) {
	if t != nil {
		t.Stop()
	}
}

func (p *packetConn) setReadDeadlineLocked(t time.Time) {
	p.readDeadline = t
	close(p.readDeadlineSet)
	p.readDeadlineSet = make(chan struct{})
}

// SetDeadline implements net.PacketConn.
func (p *packetConn) SetDeadline(t time.Time) error {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.setReadDeadlineLocked(t)
	p.writeDeadline = t
	return nil
}

// SetReadDeadline implements net.PacketConn.
func (p *packetConn) SetReadDeadline(t time.Time) error {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.setReadDeadlineLocked(t)
	return nil
}

// SetWriteDeadline implements net.PacketConn.
func (p *packetConn) SetWriteDeadline(t time.Time) error {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.writeDeadline = t
	return nil
}

// SetECN sets the ECN codepoint used by WriteTo and Write.
func (p *packetConn) SetECN(ecn ECN) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.ecn = ecn
}

// WriteTo implements net.PacketConn.
func (p *packetConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	p.lock.Lock()
	ecn := p.ecn
	p.lock.Unlock()
	return p.WriteToECN(b, addr, ecn)
}

// WriteToECN is like WriteTo but sends the packet with the given ECN
// codepoint.
func (p *packetConn) WriteToECN(b []byte, addr net.Addr, ecn ECN) (int, error) {
	p.lock.Lock()
	if p.closed {
		p.lock.Unlock()
		return 0, net.ErrClosed
	}
	deadline := p.writeDeadline
	p.lock.Unlock()

	if !deadline.IsZero() && time.Now().After(deadline) {
		return 0, os.ErrDeadlineExceeded
	}

	return p.writer.WritePacket(slices.Clone(b), PacketInfo{
		Src: p.localAddr,
		Dst: addr,
		ECN: ecn,
	})
}
