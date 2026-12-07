//go:build !quicfork

package simulation

import (
	"testing"

	"github.com/quic-go/quic-go"
)

// ccConfig returns nil for reno and fails the test for every other
// congestion controller, which needs the quicfork build tag.
func ccConfig(t *testing.T, cc string) func(*quic.Config) {
	t.Helper()
	if cc != "reno" {
		t.Fatalf("congestion controller %q needs the quicfork build tag", cc)
	}
	return nil
}
