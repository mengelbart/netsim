package netsim

import (
	"errors"
	"sync"
	"time"
)

// ErrNodeClosed is returned when writing to a closed node.
var ErrNodeClosed = errors.New("node closed")

// QueuedPacket is a packet held by a Queue.
type QueuedPacket struct {
	Payload []byte
	Info    PacketInfo
	writer  PacketWriter
}

// Queue holds packets for a QueueNode. QueueNode calls Pop when the time
// returned by Next has passed. A zero time means there is no scheduled pop.
// Pop may return nil if no packet is ready. A Queue that implements
// TcLogProvider provides the TcLog data of its QueueNode.
type Queue interface {
	Push(*QueuedPacket)
	Pop() *QueuedPacket
	Empty() bool
	Next() time.Time
}

type QueueNode struct {
	queue     Queue
	packets   chan *QueuedPacket
	close     chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func (n *QueueNode) TcLog() TcLogData {
	if p, ok := n.queue.(TcLogProvider); ok {
		return p.TcLog()
	}
	return TcLogData{}
}

func NewQueueNode(q Queue) *QueueNode {
	qn := &QueueNode{
		queue:   q,
		packets: make(chan *QueuedPacket),
		close:   make(chan struct{}),
	}
	qn.wg.Go(qn.run)
	return qn
}

func (n *QueueNode) Link(pw PacketWriter) PacketWriter {
	return PacketWriterFunc(func(b []byte, pi PacketInfo) (int, error) {
		select {
		case n.packets <- &QueuedPacket{
			Payload: b,
			Info:    pi,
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

	if !n.queue.Empty() {
		if next := n.queue.Next(); !next.IsZero() {
			timer = time.After(time.Until(next))
		}
	}

	select {
	case pkt := <-n.packets:
		n.queue.Push(pkt)
	case <-timer:
		pkt := n.queue.Pop()
		if pkt != nil {
			_, _ = pkt.writer.WritePacket(pkt.Payload, pkt.Info)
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
