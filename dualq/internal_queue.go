package dualq

import (
	"time"

	"github.com/mengelbart/netsim"
)

type queuePacket struct {
	packet   *netsim.QueuedPacket
	queuedTs time.Time
}

type internalQueue struct {
	queue []*queuePacket
	bytes int

	recurCount float64
}

func newInternalQueue() *internalQueue {
	return &internalQueue{
		queue: make([]*queuePacket, 0),
	}
}

func (q *internalQueue) push(pkt *netsim.QueuedPacket) {
	qp := &queuePacket{
		packet:   pkt,
		queuedTs: time.Now(),
	}

	q.queue = append(q.queue, qp)
	q.bytes += len(pkt.Payload)
}

func (q *internalQueue) pop() *netsim.QueuedPacket {
	if len(q.queue) == 0 {
		return nil
	}

	pkt := q.queue[0]
	q.queue[0] = nil
	q.queue = q.queue[1:]
	q.bytes -= len(pkt.packet.Payload)

	return pkt.packet
}

func (q *internalQueue) len() int {
	return len(q.queue)
}

func (q *internalQueue) time() time.Duration {
	if len(q.queue) == 0 {
		return 0
	}

	return time.Since(q.queue[0].queuedTs)
}
