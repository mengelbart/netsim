package dualq

import (
	"math"
	"testing"
	"time"

	"github.com/mengelbart/netsim"
)

func TestUpdateClampsProbability(t *testing.T) {
	q := newDualPi2(1_000_000)
	for range 10_000 {
		q.update()
	}
	if q.pPrime != 0 || q.pC != 0 || q.pCL != 0 {
		t.Fatalf("idle queue: p'=%v pC=%v pCL=%v, want 0", q.pPrime, q.pC, q.pCL)
	}

	q.cq.push(&netsim.QueuedPacket{Payload: make([]byte, 100)})
	q.cq.queue[0].queuedTs = time.Now().Add(-10 * time.Second)
	for range 10_000 {
		q.update()
	}
	if q.pPrime != 1 {
		t.Fatalf("overloaded queue: p'=%v, want 1", q.pPrime)
	}
}

func TestPushClassifiesByECN(t *testing.T) {
	cases := []struct {
		ecn netsim.ECN
		l4s bool
	}{
		{netsim.ECNNonECT, false},
		{netsim.ECNECT0, false},
		{netsim.ECNECT1, true},
		{netsim.ECNCE, true},
	}
	for _, c := range cases {
		q := newDualPi2(1_000_000)
		q.push(&netsim.QueuedPacket{Payload: make([]byte, 100), Info: netsim.PacketInfo{ECN: c.ecn}})
		if got := q.lq.len() == 1; got != c.l4s {
			t.Errorf("ECN %v: in L queue = %v, want %v", c.ecn, got, c.l4s)
		}
		if q.lq.len()+q.cq.len() != 1 {
			t.Errorf("ECN %v: packet not queued", c.ecn)
		}
	}
}

func TestPIGains(t *testing.T) {
	q := newDualPi2(1_000_000)
	if math.Abs(q.alpha-0.15) > 1e-9 {
		t.Errorf("alpha = %v, want 0.15", q.alpha)
	}
	if math.Abs(q.beta-3) > 1e-9 {
		t.Errorf("beta = %v, want 3", q.beta)
	}
}

func TestPushDropsAboveLimit(t *testing.T) {
	q := newDualPi2(1_000_000)
	if q.limit != 31_250 {
		t.Fatalf("limit = %v, want 31250", q.limit)
	}
	for range 100 {
		q.push(&netsim.QueuedPacket{Payload: make([]byte, 1000)})
	}
	if q.cq.len() != 31 {
		t.Fatalf("queued %v packets, want 31", q.cq.len())
	}
}

func TestWithLimit(t *testing.T) {
	q := NewQueue(1_000_000, 5000, WithLimit(10_000))
	for range 100 {
		q.Push(&netsim.QueuedPacket{Payload: make([]byte, 1000)})
	}
	if q.aqm.cq.len() != 10 {
		t.Fatalf("queued %v packets, want 10", q.aqm.cq.len())
	}
}
