package netsim

import (
	"net"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
)

func newTestPacketConn() *packetConn {
	w := PacketWriterFunc(func(b []byte, _ PacketInfo) (int, error) {
		return len(b), nil
	})
	return newPacketConn(w, &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}, nil)
}

func TestPacketConnCloseTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		assert.NotPanics(t, func() {
			assert.NoError(t, pc.Close())
			assert.NoError(t, pc.Close())
		})
	})
}

func TestPacketConnCloseUnblocksReadFrom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		errCh := make(chan error, 1)
		go func() {
			_, _, err := pc.ReadFrom(make([]byte, 1500))
			errCh <- err
		}()
		synctest.Wait()
		assert.NoError(t, pc.Close())
		assert.ErrorIs(t, <-errCh, net.ErrClosed)
	})
}
