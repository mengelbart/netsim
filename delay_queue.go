package netsim

import (
	"time"
)

// DelayQueue is a FIFO queue. The delay is constant, so due times are
// monotonic in push order.
type DelayQueue struct {
	delay   time.Duration
	packets []*QueuedPacket
}

func NewDelayQueue(delay time.Duration) *DelayQueue {
	return &DelayQueue{
		delay:   delay,
		packets: []*QueuedPacket{},
	}
}

func (q *DelayQueue) Push(pkt *QueuedPacket) {
	pkt.due = time.Now().Add(q.delay)
	q.packets = append(q.packets, pkt)
}

func (q *DelayQueue) Pop() *QueuedPacket {
	pkt := q.packets[0]
	q.packets[0] = nil
	q.packets = q.packets[1:]
	return pkt
}

func (q *DelayQueue) Empty() bool {
	return len(q.packets) == 0
}

func (q *DelayQueue) Next() time.Time {
	if q.Empty() {
		return time.Time{}
	}
	return q.packets[0].due
}

func (q *DelayQueue) TcLog() TcLogData {
	return TcLogData{
		Delay: q.delay.Microseconds(),
	}
}
