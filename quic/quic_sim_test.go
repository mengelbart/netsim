package quic

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/delay"
	"github.com/mengelbart/netsim/ratelimit"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/qlog"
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport := quic.Transport{Conn: serverConn}
	defer func() { _ = serverTransport.Close() }()
	clientTransport := quic.Transport{Conn: clientConn}
	defer func() { _ = clientTransport.Close() }()

	var wg sync.WaitGroup
	wg.Go(func() {
		listener, err := serverTransport.Listen(
			generateTLSConfig(),
			&quic.Config{
				Tracer: qlog.DefaultConnectionTracer,
			},
		)
		assert.NoError(t, err)
		if err != nil {
			return
		}
		defer func() { _ = listener.Close() }()
		conn, err := listener.Accept(ctx)
		assert.NoError(t, err)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseWithError(0, "by") }()
		stream, err := conn.AcceptStream(ctx)
		assert.NoError(t, err)
		if err != nil {
			return
		}
		defer func() { _ = stream.Close() }()
		_, err = io.Copy(io.Discard, stream)
		assert.ErrorIs(t, err, &quic.StreamError{
			StreamID:  stream.StreamID(),
			ErrorCode: 0,
			Remote:    true,
		})
	})

	conn, err := clientTransport.Dial(
		ctx,
		remote,
		&tls.Config{InsecureSkipVerify: true, NextProtos: []string{"simtest"}},
		&quic.Config{
			Tracer: qlog.DefaultConnectionTracer,
		},
	)
	assert.NoError(t, err)
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseWithError(0, "bye") }()
	stream, err := conn.OpenStream()
	assert.NoError(t, err)
	if err != nil {
		return
	}
	defer func() { _ = stream.Close() }()

	buf := make([]byte, 1_500_000)
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		_, err := stream.Write(buf)
		assert.NoError(t, err)
		if err != nil {
			break
		}
	}
	stream.CancelWrite(0)

	cancel()
	wg.Wait()
}

func generateTLSConfig() *tls.Config {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	template := x509.Certificate{SerialNumber: big.NewInt(1)}
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, priv.Public(), priv)
	if err != nil {
		panic(err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{certDER},
			PrivateKey:  priv,
		}},
		NextProtos: []string{"simtest"},
	}
}
