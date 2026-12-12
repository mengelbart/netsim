package simulation

import (
	"net"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/codel"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/simulation/internal/quic"
	"github.com/mengelbart/netsim/ratelimit"
	"github.com/stretchr/testify/assert"
)

type pathFactory func() []netsim.Node

func pathFactoryFunc(owd time.Duration, bandwidth float64, burst, queueSize int, headDrop bool) pathFactory {
	return func() []netsim.Node {
		nodes := []netsim.Node{}
		if bandwidth > 0 {
			nodes = append(nodes,
				netsim.NewQueueNode(ratelimit.NewQueue(float64(bandwidth), burst, queueSize, headDrop)),
			)
		}
		if owd > 0 {
			nodes = append(nodes, netsim.NewQueueNode(delay.NewQueue(owd)))
		}
		return nodes
	}
}

func codelPathFactoryFunc(owd time.Duration, bandwidth float64, burst, queueSize int, opts ...codel.Option) pathFactory {
	return func() []netsim.Node {
		return []netsim.Node{
			netsim.NewQueueNode(codel.NewQueue(bandwidth, burst, queueSize, opts...)),
			netsim.NewQueueNode(delay.NewQueue(owd)),
		}
	}
}

func TestQUIC(t *testing.T) {
	t.Setenv("QLOGDIR", t.TempDir())
	bw := float64(1_250_000) // bit/s
	owd := 20 * time.Millisecond
	bdp := int(2 * bw / 8 * owd.Seconds()) // bytes
	cases := []struct {
		name     string
		forward  pathFactory
		backward pathFactory
	}{
		{
			name:     "bdp=1,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, bdp, false),
		},
		{
			name:     "bdp=2,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, 2*bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, 2*bdp, false),
		},
		{
			name:     "bdp=10,headDrop=false",
			forward:  pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
			backward: pathFactoryFunc(owd, bw, 5000, 10*bdp, false),
		},
		{
			name:     "bdp=1,headDrop=true",
			forward:  pathFactoryFunc(owd, bw, 5000, bdp, true),
			backward: pathFactoryFunc(owd, bw, 5000, bdp, true),
		},
		{
			name:     "bdp=10,headDrop=true",
			forward:  pathFactoryFunc(owd, bw, 5000, 10*bdp, true),
			backward: pathFactoryFunc(owd, bw, 5000, 10*bdp, true),
		},
		{
			name:     "bdp=10,codel",
			forward:  codelPathFactoryFunc(owd, bw, 5000, 10*bdp),
			backward: codelPathFactoryFunc(owd, bw, 5000, 10*bdp),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := netsim.NewNet(tc.forward(), tc.backward())
				serverConn, clientConn := newConnPair(t, n)
				runTransfer(t, serverConn, clientConn, clientConn.RemoteAddr(), 10*time.Second)
				assert.NoError(t, n.Close())
				synctest.Wait()
			})
		})
	}
}

func newConnPair(t *testing.T, n *netsim.Net) (server, client *netsim.PacketConn) {
	t.Helper()
	left := n.NIC(netsim.LeftLocation, netip.MustParseAddr("10.0.0.1"))
	server, err := left.ListenPacket("udp", "10.0.0.1:8080")
	assert.NoError(t, err)
	right := n.NIC(netsim.RightLocation, netip.MustParseAddr("10.0.0.2"))
	client, err = right.Dial("udp", "10.0.0.1:8080")
	assert.NoError(t, err)
	return server, client
}

// runTransfer runs a QUIC server on serverConn and a client on clientConn
// that sends data to the server for duration d.
func runTransfer(t *testing.T, serverConn, clientConn net.PacketConn, remote net.Addr, d time.Duration) {
	t.Helper()
	ctx := t.Context()
	var wg sync.WaitGroup
	wg.Go(func() {
		_, err := quic.RunServer(ctx, serverConn)
		assert.NoError(t, err)
	})
	assert.NoError(t, quic.RunClient(ctx, clientConn, remote, d))
	wg.Wait()
}
