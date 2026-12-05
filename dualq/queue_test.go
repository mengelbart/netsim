package dualq

import (
	"testing"
	"time"
)

func TestUpdateClampsProbability(t *testing.T) {
	q := newDualPi2(1_000_000)
	for range 10_000 {
		q.update()
	}
	if q.p_prime != 0 || q.p_C != 0 || q.p_CL != 0 {
		t.Fatalf("idle queue: p'=%v p_C=%v p_CL=%v, want 0", q.p_prime, q.p_C, q.p_CL)
	}

	q.cq.push(&packet{payload: make([]byte, 100)})
	q.cq.queue[0].queuedTs = time.Now().Add(-10 * time.Second)
	for range 10_000 {
		q.update()
	}
	if q.p_prime != 1 {
		t.Fatalf("overloaded queue: p'=%v, want 1", q.p_prime)
	}
}
