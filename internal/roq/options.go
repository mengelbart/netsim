package roq

import "fmt"

// SenderOption configures RunSender.
type SenderOption func(*senderConfig)

type senderConfig struct {
	onTargetBitrate func(bps int)
	headroom        float64
	mode            Mode
}

func newSenderConfig(opts []SenderOption) senderConfig {
	cfg := senderConfig{headroom: defaultHeadroom}
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}

// WithTargetBitrateHandler sets f to be called with every new target bitrate
// in bit/s. f is called from a separate goroutine.
func WithTargetBitrateHandler(f func(bps int)) SenderOption {
	return func(c *senderConfig) { c.onTargetBitrate = f }
}

// WithHeadroom scales the rate derived from the congestion window by k. The
// default is 0.9.
func WithHeadroom(k float64) SenderOption {
	return func(c *senderConfig) { c.headroom = k }
}

// Mode selects how RunSender maps RTP packets to QUIC.
type Mode int

const (
	// ModeDatagram sends every RTP packet in its own QUIC datagram.
	ModeDatagram Mode = iota
	// ModeStreamPerFrame sends all RTP packets of a frame on a new QUIC
	// stream.
	ModeStreamPerFrame
)

// String returns the name of m.
func (m Mode) String() string {
	switch m {
	case ModeDatagram:
		return "datagram"
	case ModeStreamPerFrame:
		return "stream-per-frame"
	default:
		return fmt.Sprintf("Mode(%d)", int(m))
	}
}

// WithMode sets the transport mode. The default is ModeDatagram.
func WithMode(m Mode) SenderOption {
	return func(c *senderConfig) { c.mode = m }
}

// ReceiverOption configures RunReceiver.
type ReceiverOption func(*receiverConfig)

type receiverConfig struct{}

func newReceiverConfig(opts []ReceiverOption) receiverConfig {
	var cfg receiverConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	return cfg
}
