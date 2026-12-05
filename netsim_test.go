package netsim

import (
	"fmt"
	netpkg "net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNetSim(t *testing.T) {
	net := NewNet([]Node{}, []Node{})
	leftNic := net.NIC(LeftLocation, netip.MustParseAddr("127.0.0.1"))
	rightNic := net.NIC(RightLocation, netip.MustParseAddr("127.0.0.1"))
	leftConn, err := leftNic.Dial("udp", "127.0.0.1:8080")
	assert.NoError(t, err)
	rightConn, err := rightNic.ListenPacket("udp", "127.0.0.1:8080")
	assert.NoError(t, err)

	data := []byte("hello world")
	n, err := leftConn.Write(data)
	assert.NoError(t, err)
	assert.Equal(t, n, len(data))

	buf := make([]byte, 1500)
	m, err := rightConn.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, m, n)
}

func TestNetECNRoundTrip(t *testing.T) {
	net := NewNet([]Node{NewQueueNode(NewDelayQueue(time.Millisecond))}, []Node{})
	defer func() { _ = net.Close() }()
	leftNic := net.NIC(LeftLocation, netip.MustParseAddr("10.0.0.1"))
	rightNic := net.NIC(RightLocation, netip.MustParseAddr("10.0.0.2"))
	sender, err := leftNic.Dial("udp", "10.0.0.2:8080")
	assert.NoError(t, err)
	receiver, err := rightNic.ListenPacket("udp", "10.0.0.2:8080")
	assert.NoError(t, err)

	buf := make([]byte, 1500)
	codepoints := []ECN{ECNNonECT, ECNECT1, ECNECT0, ECNCE}

	t.Run("WriteToECN", func(t *testing.T) {
		for _, ecn := range codepoints {
			_, err := sender.WriteToECN([]byte("x"), sender.RemoteAddr(), ecn)
			assert.NoError(t, err)
			n, addr, got, err := receiver.ReadFromECN(buf)
			assert.NoError(t, err)
			assert.Equal(t, 1, n)
			assert.Equal(t, sender.LocalAddr(), addr)
			assert.Equal(t, ecn, got)
		}
	})

	t.Run("SetECN", func(t *testing.T) {
		for _, ecn := range codepoints {
			sender.SetECN(ecn)
			_, err := sender.Write([]byte("x"))
			assert.NoError(t, err)
			_, _, got, err := receiver.ReadFromECN(buf)
			assert.NoError(t, err)
			assert.Equal(t, ecn, got)
		}
	})
}

func TestNetWriteCopiesBuffer(t *testing.T) {
	net := NewNet([]Node{NewQueueNode(NewDelayQueue(time.Millisecond))}, []Node{})
	defer func() { _ = net.Close() }()
	sender, err := net.NIC(LeftLocation, netip.MustParseAddr("10.0.0.1")).Dial("udp", "10.0.0.2:8080")
	assert.NoError(t, err)
	receiver, err := net.NIC(RightLocation, netip.MustParseAddr("10.0.0.2")).ListenPacket("udp", "10.0.0.2:8080")
	assert.NoError(t, err)

	data := []byte("hello")
	_, err = sender.Write(data)
	assert.NoError(t, err)
	copy(data, "xxxxx")

	buf := make([]byte, 1500)
	n, err := receiver.Read(buf)
	assert.NoError(t, err)
	assert.Equal(t, "hello", string(buf[:n]))
}

func TestNetNICReturnsExisting(t *testing.T) {
	net := NewNet([]Node{}, []Node{})
	addr := netip.MustParseAddr("10.0.0.1")
	left := net.NIC(LeftLocation, addr)
	assert.Same(t, left, net.NIC(LeftLocation, addr))
	right := net.NIC(RightLocation, addr)
	assert.NotSame(t, left, right)
	assert.Same(t, right, net.NIC(RightLocation, addr))

	pc, err := left.ListenPacket("udp", "10.0.0.1:8080")
	assert.NoError(t, err)
	net.NIC(LeftLocation, addr)
	assert.NoError(t, net.Close())
	_, _, err = pc.ReadFrom(make([]byte, 1500))
	assert.ErrorIs(t, err, netpkg.ErrClosed)
}

func TestNetCloseUnblocksReaders(t *testing.T) {
	net := NewNet([]Node{NewQueueNode(NewDelayQueue(time.Millisecond))}, []Node{})
	leftNic := net.NIC(LeftLocation, netip.MustParseAddr("10.0.0.1"))
	rightNic := net.NIC(RightLocation, netip.MustParseAddr("10.0.0.2"))
	leftConn, err := leftNic.Dial("udp", "10.0.0.2:8080")
	assert.NoError(t, err)
	rightConn, err := rightNic.ListenPacket("udp", "10.0.0.2:8080")
	assert.NoError(t, err)

	errCh := make(chan error, 2)
	for _, c := range []*PacketConn{leftConn, rightConn} {
		go func() {
			_, _, err := c.ReadFrom(make([]byte, 1500))
			errCh <- err
		}()
	}

	assert.NoError(t, net.Close())
	for range 2 {
		select {
		case err := <-errCh:
			assert.ErrorIs(t, err, netpkg.ErrClosed)
		case <-time.After(time.Second):
			t.Fatal("reader not unblocked by Net.Close")
		}
	}
	assert.Empty(t, leftNic.conns)
	assert.Empty(t, rightNic.conns)
}

func TestNetConcurrentSetupDuringTraffic(t *testing.T) {
	net := NewNet([]Node{NewQueueNode(NewDelayQueue(time.Millisecond))}, []Node{})
	defer func() { _ = net.Close() }()
	leftNic := net.NIC(LeftLocation, netip.MustParseAddr("10.0.0.1"))
	rightNic := net.NIC(RightLocation, netip.MustParseAddr("10.0.0.2"))
	sender, err := leftNic.Dial("udp", "10.0.0.2:8080")
	assert.NoError(t, err)

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			_, _ = sender.Write([]byte("x"))
		}
	})

	for i := range 100 {
		pc, err := rightNic.ListenPacket("udp", fmt.Sprintf("10.0.0.2:%d", 8080+i%2))
		if err == nil {
			assert.NoError(t, pc.Close())
		}
		pc, err = rightNic.Dial("udp", "10.0.0.1:1")
		assert.NoError(t, err)
		assert.NoError(t, pc.Close())
		net.NIC(RightLocation, netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}))
	}
	close(done)
	wg.Wait()
}
