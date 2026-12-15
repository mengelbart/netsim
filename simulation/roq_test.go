package simulation

import (
	"net/netip"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/simulation/internal/media"
	"github.com/mengelbart/netsim/simulation/internal/roq"
	"github.com/mengelbart/syncodec"
	"github.com/quic-go/quic-go"
	"github.com/stretchr/testify/assert"
)

// frameDeadline is the age after which the deadline variants drop a frame.
const frameDeadline = 200 * time.Millisecond

func TestRoQ(t *testing.T) {
	if os.Getenv("QLOGDIR") == "" {
		t.Setenv("QLOGDIR", t.TempDir())
	}
	for _, cc := range congestionControllers(t) {
		t.Run("cc="+cc, func(t *testing.T) {
			testRoQ(t, ccConfig(t, cc))
		})
	}
}

func testRoQ(t *testing.T, quicConfig func(*quic.Config)) {
	variants := []struct {
		name string
		opts []roq.SenderOption
	}{
		{"datagram", []roq.SenderOption{roq.WithMode(roq.ModeDatagram)}},
		{"datagram-deadline", []roq.SenderOption{
			roq.WithMode(roq.ModeDatagram), roq.WithFrameDeadline(frameDeadline)}},
		{"stream-per-frame", []roq.SenderOption{roq.WithMode(roq.ModeStreamPerFrame)}},
		{"stream-per-frame-deadline", []roq.SenderOption{
			roq.WithMode(roq.ModeStreamPerFrame), roq.WithFrameDeadline(frameDeadline)}},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			for _, tc := range mediaScenarios() {
				t.Run(tc.name, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						n := netsim.NewNet(tc.forward(), tc.backward())
						senderConn, err := n.NIC(netsim.LeftLocation, netip.MustParseAddr("10.0.0.1")).
							ListenPacket("udp4", "10.0.0.1:0")
						assert.NoError(t, err)
						receiverConn, err := n.NIC(netsim.RightLocation, netip.MustParseAddr("10.0.0.2")).
							ListenPacket("udp4", "10.0.0.2:8080")
						assert.NoError(t, err)

						waitCross := startCrossTraffic(t, n, tc)
						ctx := t.Context()
						var wg sync.WaitGroup
						var stats media.ReceiverStats
						rec := media.NewRecorder()
						wg.Go(func() {
							var err error
							stats, err = roq.RunReceiver(ctx, receiverConn,
								roq.WithReceiverRecorder(rec), roq.WithReceiverQUICConfig(quicConfig))
							assert.NoError(t, err)
						})
						gen, err := syncodec.NewStatisticalGenerator(append([]syncodec.Option{
							syncodec.WithInitialTargetBitrate(1_000_000),
							syncodec.WithSeed(1),
						}, tc.encoderOptions...)...)
						assert.NoError(t, err)
						start := time.Now()
						var lastLog time.Time
						logTargetBitrate := func(bps int) {
							if now := time.Now(); now.Sub(lastLog) >= time.Second {
								lastLog = now
								t.Logf("t=%v target bitrate %d bit/s", now.Sub(start), bps)
							}
						}
						assert.NoError(t, roq.RunSender(ctx, senderConn, receiverConn.LocalAddr(), gen, tc.duration,
							append([]roq.SenderOption{roq.WithTargetBitrateHandler(logTargetBitrate),
								roq.WithRecorder(rec), roq.WithQUICConfig(quicConfig)}, v.opts...)...))
						wg.Wait()
						waitCross()
						assert.Greater(t, stats.Packets, 0)
						t.Logf("received %d packets, %d bytes", stats.Packets, stats.Bytes)
						writeRecording(t, rec)
						writeLink(t, tc)

						assert.NoError(t, n.Close())
						synctest.Wait()
					})
				})
			}
		})
	}
}
