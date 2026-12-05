package netsim

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDelayQueueFIFOWithEqualDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewDelayQueue(10 * time.Millisecond)
		pkts := make([]*QueuedPacket, 10)
		for i := range pkts {
			pkts[i] = &QueuedPacket{Payload: []byte{byte(i)}}
			q.Push(pkts[i])
		}
		due := time.Now().Add(10 * time.Millisecond)
		for i := range pkts {
			assert.False(t, q.Empty())
			assert.Equal(t, due, q.Next())
			assert.Same(t, pkts[i], q.Pop())
		}
		assert.True(t, q.Empty())
	})
}
