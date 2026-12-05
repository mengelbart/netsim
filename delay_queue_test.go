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
		pkts := make([]*queuedPacket, 10)
		for i := range pkts {
			pkts[i] = &queuedPacket{payload: []byte{byte(i)}}
			q.push(pkts[i])
		}
		due := time.Now().Add(10 * time.Millisecond)
		for i := range pkts {
			assert.False(t, q.empty())
			assert.Equal(t, due, q.next())
			assert.Same(t, pkts[i], q.pop())
		}
		assert.True(t, q.empty())
	})
}
