package netsim

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// testQueue is a FIFO queue that delays every packet by a constant duration.
type testQueue struct {
	delay   time.Duration
	packets []*QueuedPacket
	due     []time.Time
}

func newTestQueue(delay time.Duration) *testQueue {
	return &testQueue{delay: delay}
}

func (q *testQueue) Push(pkt *QueuedPacket) {
	q.packets = append(q.packets, pkt)
	q.due = append(q.due, time.Now().Add(q.delay))
}

func (q *testQueue) Pop() *QueuedPacket {
	pkt := q.packets[0]
	q.packets = q.packets[1:]
	q.due = q.due[1:]
	return pkt
}

func (q *testQueue) Empty() bool {
	return len(q.packets) == 0
}

func (q *testQueue) Next() time.Time {
	if q.Empty() {
		return time.Time{}
	}
	return q.due[0]
}

func TestQueueNodeDelaysPackets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		qn := NewQueueNode(newTestQueue(time.Second))
		ch := make(chan []byte, 1)
		w := qn.Link(PacketWriterFunc(func(b []byte, _ PacketInfo) (int, error) {
			ch <- b
			return len(b), nil
		}))
		start := time.Now()
		payload := make([]byte, 1000)
		payload[17] = 0x17
		n, err := w.WritePacket(payload, PacketInfo{})
		assert.NoError(t, err)
		assert.Equal(t, 1000, n)
		assert.Equal(t, payload, <-ch)
		assert.GreaterOrEqual(t, time.Since(start), time.Second)
		assert.NoError(t, qn.Close())
	})
}

func TestQueueNodeTcLog(t *testing.T) {
	qn := NewQueueNode(newTestQueue(time.Second))
	t.Cleanup(func() { assert.NoError(t, qn.Close()) })
	assert.Equal(t, TcLogData{}, qn.TcLog())
}
