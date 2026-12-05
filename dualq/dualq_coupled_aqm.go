package dualq

import (
	"context"
	"sync"
	"time"

	"github.com/mengelbart/netsim"
	"golang.org/x/time/rate"
)

type packet struct {
	payload []byte
	info    netsim.PacketInfo
	writer  netsim.PacketWriter
}

func (p *packet) mark() {
	p.info.ECN = netsim.ECNCE
}

type Node struct {
	ctx       context.Context
	cancelCtx context.CancelFunc
	queue     chan *packet
	wg        sync.WaitGroup

	limiter  *rate.Limiter
	linkRate float64
	aqm      *dualPi2
}

func (nd *Node) TcLog() netsim.TcLogData {
	return netsim.TcLogData{
		Bandwidth: nd.linkRate,
		Burst:     nd.limiter.Burst(),
		Limit:     nd.aqm.limit,
	}
}

func NewRateQueue(bitrate float64, burst int) netsim.Node {
	ctx, cancel := context.WithCancel(context.Background())
	w := &Node{
		ctx:       ctx,
		cancelCtx: cancel,
		queue:     make(chan *packet, 1),
		wg:        sync.WaitGroup{},
		limiter:   rate.NewLimiter(rate.Limit(bitrate/8), burst), // convert bit/s byte/s
		linkRate:  bitrate,
		aqm:       newDualPi2(int(bitrate)),
	}
	w.wg.Go(w.run)
	return w
}

func (nd *Node) Link(pw netsim.PacketWriter) netsim.PacketWriter {
	return netsim.PacketWriterFunc(func(b []byte, a netsim.PacketInfo) (int, error) {
		// Packets larger than the burst can never be sent by the limiter.
		if len(b) > nd.limiter.Burst() {
			return len(b), nil
		}
		pkt := &packet{
			payload: make([]byte, len(b)),
			info:    a,
			writer:  pw,
		}
		n := copy(pkt.payload, b)
		select {
		case nd.queue <- pkt:
		case <-nd.ctx.Done(): // Abort if node is closed
			return 0, netsim.ErrNodeClosed
		}
		return n, nil
	})
}

func (nd *Node) run() {
	queue := nd.aqm

	ticker := time.NewTicker(queue.tUpdate)
	defer ticker.Stop()

	for {
		var timer <-chan time.Time
		if !queue.empty() {
			timer = time.After(time.Until(nd.nextSent()))
		}

		select {
		case <-nd.ctx.Done():
			return
		case <-ticker.C:
			queue.update()
		case pkt := <-nd.queue:
			queue.push(pkt)
		case <-timer:
			pkt := queue.pop()
			if pkt != nil {
				_, _ = pkt.writer.WritePacket(pkt.payload, pkt.info)
				nd.limiter.ReserveN(time.Now(), len(pkt.payload))
			}
		}
	}
}

func (nd *Node) nextSent() time.Time {
	// TODO: currently we check for MTU independent of actual packet size
	n := min(mtu, nd.limiter.Burst())

	now := time.Now()
	if nd.limiter.TokensAt(now) >= float64(n) {
		return now
	}
	res := nd.limiter.ReserveN(now, n)
	delay := res.Delay()
	res.Cancel()
	return now.Add(delay)
}

// Close implements netsim.Node.
func (nd *Node) Close() error {
	nd.cancelCtx()
	nd.wg.Wait()
	return nil
}
