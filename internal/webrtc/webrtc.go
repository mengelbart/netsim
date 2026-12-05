// Package webrtc provides pion/webrtc peers and signaling for simulations.
package webrtc

import (
	"context"

	pionwebrtc "github.com/pion/webrtc/v4"
)

// Signaler exchanges session descriptions with a remote peer.
type Signaler interface {
	// Send delivers desc to the remote peer.
	Send(ctx context.Context, desc pionwebrtc.SessionDescription) error
	// Receive blocks until a session description from the remote peer arrives.
	Receive(ctx context.Context) (pionwebrtc.SessionDescription, error)
}
