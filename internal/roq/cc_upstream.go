//go:build !quicfork

package roq

import "github.com/quic-go/quic-go"

func usesPacingRate(*quic.Config) bool { return false }

func pacingRate(quic.ConnectionStats) uint64 { return 0 }
