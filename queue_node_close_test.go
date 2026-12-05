package netsim

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestQueueNodeCloseWhileWriting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := NewQueueNode(NewDelayQueue(10 * time.Millisecond))
		w := qn.Link(PacketWriterFunc(func(b []byte, _ PacketInfo) (int, error) {
			return len(b), nil
		}))

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				if _, err := w.WritePacket(make([]byte, 100), PacketInfo{}); err != nil {
					return
				}
				time.Sleep(time.Millisecond)
			}
		}()

		time.Sleep(time.Second)
		assert.NoError(t, qn.Close())
		<-done

		assert.NoError(t, qn.Close())
		_, err := w.WritePacket(make([]byte, 100), PacketInfo{})
		assert.ErrorIs(t, err, ErrNodeClosed)
	})
}
