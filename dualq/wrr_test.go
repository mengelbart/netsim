package dualq

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWrrBothQueuesBacklogged(t *testing.T) {
	w := newWrr()
	for range 3 {
		for range w.l4sWeight {
			assert.True(t, w.schedule(true, true))
		}
		assert.False(t, w.schedule(true, true))
	}
}

func TestWrrOnlyL4S(t *testing.T) {
	w := newWrr()
	for range 5 * w.l4sWeight {
		assert.True(t, w.schedule(true, false))
	}
}

func TestWrrOnlyClassic(t *testing.T) {
	w := newWrr()
	for range 5 {
		assert.False(t, w.schedule(false, true))
		assert.Equal(t, 0, w.count)
	}
}

func TestWrrEmptyClassicStartsNewRound(t *testing.T) {
	w := newWrr()
	for range w.l4sWeight {
		assert.True(t, w.schedule(true, false))
	}
	// Classic turn with empty classic queue counts as first L4S of a new round.
	assert.True(t, w.schedule(true, false))
	assert.Equal(t, 1, w.count)
	for range w.l4sWeight - 1 {
		assert.True(t, w.schedule(true, true))
	}
	assert.False(t, w.schedule(true, true))
}

func TestWrrEmptyL4SRestartsRound(t *testing.T) {
	w := newWrr()
	for range 5 {
		assert.True(t, w.schedule(true, true))
	}
	assert.False(t, w.schedule(false, true))
	for range w.l4sWeight {
		assert.True(t, w.schedule(true, true))
	}
	assert.False(t, w.schedule(true, true))
}

func TestWrrPanicsWhenBothEmpty(t *testing.T) {
	assert.Panics(t, func() { newWrr().schedule(false, false) })
}
