package netsim

import (
	"time"

	"golang.org/x/time/rate"
)

type RateQueue struct {
	limiter     *rate.Limiter
	packets     []*queuedPacket
	queueSize   int
	currentSize int
	headDrop    bool
}

func NewRateQueue(bitrate float64, burst int, queueSize int, headDrop bool) *RateQueue {
	return &RateQueue{
		limiter:     rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		packets:     []*queuedPacket{},
		queueSize:   queueSize,
		currentSize: 0,
		headDrop:    headDrop,
	}
}

func (q *RateQueue) push(pkt *queuedPacket) {
	// Packets larger than the burst can never be sent by the limiter.
	if len(pkt.payload) > q.limiter.Burst() {
		return
	}
	if q.headDrop {
		for q.currentSize+len(pkt.payload) >= q.queueSize && len(q.packets) > 0 {
			q.currentSize -= len(q.packets[0].payload)
			q.packets[0] = nil
			q.packets = q.packets[1:]
		}
	}
	if q.currentSize+len(pkt.payload) >= q.queueSize {
		return
	}
	q.packets = append(q.packets, pkt)
	q.currentSize += len(pkt.payload)
}

func (q *RateQueue) pop() (pkt *queuedPacket) {
	if q.empty() {
		return nil
	}
	if !q.limiter.AllowN(time.Now(), len(q.packets[0].payload)) {
		return nil
	}
	pkt, q.packets = q.packets[0], q.packets[1:]
	q.currentSize -= len(pkt.payload)
	return pkt
}

func (q *RateQueue) empty() bool {
	return len(q.packets) == 0
}

func (q *RateQueue) next() time.Time {
	if q.empty() {
		return time.Time{}
	}
	now := time.Now()
	if q.limiter.TokensAt(now) > float64(len(q.packets[0].payload)) {
		return now
	}
	res := q.limiter.ReserveN(now, len(q.packets[0].payload))
	delay := res.Delay()
	res.Cancel()
	return now.Add(delay)
}
