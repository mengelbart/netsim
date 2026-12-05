package netsim

import (
	"net"
	"os"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func newTestPacketConn() *PacketConn {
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

func assertTimeout(t *testing.T, err error) {
	t.Helper()
	assert.ErrorIs(t, err, os.ErrDeadlineExceeded)
	var netErr net.Error
	if assert.ErrorAs(t, err, &netErr) {
		assert.True(t, netErr.Timeout())
	}
}

func TestPacketConnReadDeadlineExceeded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		assert.NoError(t, pc.SetReadDeadline(time.Now().Add(time.Second)))
		_, _, err := pc.ReadFrom(make([]byte, 1500))
		assertTimeout(t, err)
	})
}

func TestPacketConnWriteDeadlineExceeded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		assert.NoError(t, pc.SetWriteDeadline(time.Now().Add(-time.Second)))
		_, err := pc.WriteTo([]byte("x"), &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 2})
		assertTimeout(t, err)
	})
}

func TestPacketConnSetReadDeadlineUnblocksReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		const readers = 5
		errCh := make(chan error, readers)
		for range readers {
			go func() {
				_, _, err := pc.ReadFrom(make([]byte, 1500))
				errCh <- err
			}()
		}
		synctest.Wait()
		assert.NoError(t, pc.SetReadDeadline(time.Now().Add(-time.Second)))
		for range readers {
			assertTimeout(t, <-errCh)
		}
	})
}

func TestPacketConnSetReadDeadlineExtendsBlockedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		start := time.Now()
		assert.NoError(t, pc.SetReadDeadline(start.Add(time.Second)))
		errCh := make(chan error, 1)
		go func() {
			_, _, err := pc.ReadFrom(make([]byte, 1500))
			errCh <- err
		}()
		synctest.Wait()
		assert.NoError(t, pc.SetReadDeadline(start.Add(5*time.Second)))
		assertTimeout(t, <-errCh)
		assert.Equal(t, 5*time.Second, time.Since(start))
	})
}

func TestPacketConnClearReadDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := newTestPacketConn()
		assert.NoError(t, pc.SetReadDeadline(time.Now().Add(time.Second)))
		errCh := make(chan error, 1)
		go func() {
			_, _, err := pc.ReadFrom(make([]byte, 1500))
			errCh <- err
		}()
		synctest.Wait()
		assert.NoError(t, pc.SetDeadline(time.Time{}))
		time.Sleep(10 * time.Second)
		synctest.Wait()
		assert.Empty(t, errCh)
		assert.NoError(t, pc.Close())
		assert.ErrorIs(t, <-errCh, net.ErrClosed)
	})
}
