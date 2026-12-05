package netsim

import (
	"time"
)

// DelayQueue is a FIFO queue. The delay is constant, so due times are
// monotonic in push order.
type DelayQueue struct {
	delay   time.Duration
	packets []*queuedPacket
}

func NewDelayQueue(delay time.Duration) *DelayQueue {
	return &DelayQueue{
		delay:   delay,
		packets: []*queuedPacket{},
	}
}

func (q *DelayQueue) push(pkt *queuedPacket) {
	pkt.due = time.Now().Add(q.delay)
	q.packets = append(q.packets, pkt)
}

func (q *DelayQueue) pop() *queuedPacket {
	pkt := q.packets[0]
	q.packets[0] = nil
	q.packets = q.packets[1:]
	return pkt
}

func (q *DelayQueue) empty() bool {
	return len(q.packets) == 0
}

func (q *DelayQueue) next() time.Time {
	if q.empty() {
		return time.Time{}
	}
	return q.packets[0].due
}
