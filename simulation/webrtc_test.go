package simulation

import (
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/internal/media"
	"github.com/mengelbart/netsim/internal/webrtc"
	"github.com/mengelbart/syncodec"
	"github.com/stretchr/testify/assert"
)

func TestWebRTC(t *testing.T) {
	testWebRTC(t, webrtc.FeedbackTWCC)
}

func TestWebRTCCCFB(t *testing.T) {
	testWebRTC(t, webrtc.FeedbackCCFB)
}

func testWebRTC(t *testing.T, fb webrtc.Feedback) {
	for _, tc := range mediaScenarios() {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				n := netsim.NewNet(tc.forward(), tc.backward())
				senderConn, err := n.NIC(netsim.LeftLocation, netip.MustParseAddr("10.0.0.1")).
					ListenPacket("udp4", "10.0.0.1:0")
				assert.NoError(t, err)
				receiverConn, err := n.NIC(netsim.RightLocation, netip.MustParseAddr("10.0.0.2")).
					ListenPacket("udp4", "10.0.0.2:0")
				assert.NoError(t, err)

				senderSig, receiverSig := webrtc.NewSignalingPair(50 * time.Millisecond)
				waitCross := startCrossTraffic(t, n, tc)
				ctx := t.Context()
				var wg sync.WaitGroup
				var stats webrtc.ReceiverStats
				rec := media.NewRecorder()
				wg.Go(func() {
					var err error
					stats, err = webrtc.RunReceiver(ctx, receiverConn, receiverSig,
						webrtc.WithReceiverFeedback(fb),
						webrtc.WithReceiverRecorder(rec))
					assert.NoError(t, err)
				})
				gen, err := syncodec.NewStatisticalGenerator(
					syncodec.WithInitialTargetBitrate(1_000_000),
					syncodec.WithSeed(1),
				)
				assert.NoError(t, err)
				start := time.Now()
				var lastLog time.Time
				logTargetBitrate := func(bps int) {
					if now := time.Now(); now.Sub(lastLog) >= time.Second {
						lastLog = now
						t.Logf("t=%v target bitrate %d bit/s", now.Sub(start), bps)
					}
				}
				assert.NoError(t, webrtc.RunSender(ctx, senderConn, senderSig, gen, tc.duration,
					webrtc.WithFeedback(fb),
					webrtc.WithTargetBitrateHandler(logTargetBitrate),
					webrtc.WithRecorder(rec)))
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
}
