package netsim

import (
	"time"

	"golang.org/x/time/rate"
)

type RateQueue struct {
	limiter     *rate.Limiter
	packets     []*QueuedPacket
	queueSize   int
	currentSize int
	headDrop    bool
}

func NewRateQueue(bitrate float64, burst int, queueSize int, headDrop bool) *RateQueue {
	return &RateQueue{
		limiter:     rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		packets:     []*QueuedPacket{},
		queueSize:   queueSize,
		currentSize: 0,
		headDrop:    headDrop,
	}
}

func (q *RateQueue) Push(pkt *QueuedPacket) {
	// Packets larger than the burst can never be sent by the limiter.
	if len(pkt.Payload) > q.limiter.Burst() {
		return
	}
	if q.headDrop {
		for q.currentSize+len(pkt.Payload) > q.queueSize && len(q.packets) > 0 {
			q.currentSize -= len(q.packets[0].Payload)
			q.packets[0] = nil
			q.packets = q.packets[1:]
		}
	}
	if q.currentSize+len(pkt.Payload) > q.queueSize {
		return
	}
	q.packets = append(q.packets, pkt)
	q.currentSize += len(pkt.Payload)
}

func (q *RateQueue) Pop() (pkt *QueuedPacket) {
	if q.Empty() {
		return nil
	}
	if !q.limiter.AllowN(time.Now(), len(q.packets[0].Payload)) {
		return nil
	}
	pkt = q.packets[0]
	q.packets[0] = nil
	q.packets = q.packets[1:]
	q.currentSize -= len(pkt.Payload)
	return pkt
}

func (q *RateQueue) Empty() bool {
	return len(q.packets) == 0
}

func (q *RateQueue) Next() time.Time {
	if q.Empty() {
		return time.Time{}
	}
	now := time.Now()
	if q.limiter.TokensAt(now) > float64(len(q.packets[0].Payload)) {
		return now
	}
	res := q.limiter.ReserveN(now, len(q.packets[0].Payload))
	delay := res.Delay()
	res.Cancel()
	return now.Add(delay)
}

func (q *RateQueue) TcLog() TcLogData {
	return TcLogData{
		Bandwidth: float64(q.limiter.Limit()) * 8,
		Burst:     q.limiter.Burst(),
		Limit:     q.queueSize,
	}
}
