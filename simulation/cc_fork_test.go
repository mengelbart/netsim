//go:build quicfork

package simulation

import (
	"testing"

	"github.com/quic-go/quic-go"
)

// ccConfig returns a function that selects the congestion controller cc in a
// QUIC config.
func ccConfig(t *testing.T, cc string) func(*quic.Config) {
	t.Helper()
	return func(c *quic.Config) { c.CongestionControl = cc }
}
