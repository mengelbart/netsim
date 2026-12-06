package roq

// SenderOption configures RunSender.
type SenderOption func(*senderConfig)

type senderConfig struct {
	onTargetBitrate func(bps int)
	headroom        float64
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
