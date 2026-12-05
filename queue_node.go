package netsim

import (
	"errors"
	"slices"
	"sync"
	"time"
)

// ErrNodeClosed is returned when writing to a closed node.
var ErrNodeClosed = errors.New("node closed")

type queuedPacket struct {
	payload []byte
	info    PacketInfo
	writer  PacketWriter
	due     time.Time
}

type queue interface {
	push(*queuedPacket)
	pop() *queuedPacket
	empty() bool
	next() time.Time
}

type QueueNode struct {
	queue     queue
	packets   chan *queuedPacket
	close     chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func (n *QueueNode) TcLog() TcLogData {
	switch q := n.queue.(type) {
	case *DelayQueue:
		return TcLogData{
			Delay: q.delay.Microseconds(),
		}
	case *RateQueue:
		return TcLogData{
			Bandwidth: float64(q.limiter.Limit()) * 8,
			Burst:     q.limiter.Burst(),
			Limit:     q.queueSize,
		}
	default:
		return TcLogData{}
	}
}

func NewQueueNode(q queue) *QueueNode {
	qn := &QueueNode{
		queue:   q,
		packets: make(chan *queuedPacket),
		close:   make(chan struct{}),
	}
	qn.wg.Go(qn.run)
	return qn
}

func (n *QueueNode) Link(pw PacketWriter) PacketWriter {
	return PacketWriterFunc(func(b []byte, pi PacketInfo) (int, error) {
		select {
		case n.packets <- &queuedPacket{
			payload: slices.Clone(b),
			info:    pi,
			writer:  pw,
		}:
		case <-n.close:
			return 0, ErrNodeClosed
		}

		return len(b), nil
	})
}

func (n *QueueNode) run() {
	for {
		if !n.schedule() {
			return
		}
	}
}

func (n *QueueNode) schedule() bool {
	var timer <-chan time.Time

	if !n.queue.empty() {
		timer = time.After(time.Until(n.queue.next()))
	}

	select {
	case pkt := <-n.packets:
		n.queue.push(pkt)
	case <-timer:
		pkt := n.queue.pop()
		if pkt != nil {
			_, _ = pkt.writer.WritePacket(pkt.payload, pkt.info)
		}

	case <-n.close:
		return false
	}
	return true
}

func (n *QueueNode) Close() error {
	n.closeOnce.Do(func() {
		close(n.close)
	})
	n.wg.Wait()
	return nil
}
