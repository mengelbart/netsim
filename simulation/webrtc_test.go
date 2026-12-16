package simulation

import (
	"net/netip"
	"os"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mengelbart/netsim"
	"github.com/mengelbart/netsim/simulation/internal/media"
	"github.com/mengelbart/netsim/simulation/internal/roq"
	"github.com/mengelbart/netsim/simulation/internal/webrtc"
	"github.com/mengelbart/syncodec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebRTC(t *testing.T) {
	testWebRTC(t, webrtc.FeedbackTWCC, "")
}

func TestWebRTCCCFB(t *testing.T) {
	testWebRTC(t, webrtc.FeedbackCCFB, "")
}

// TestWebRTCCCA runs the cca controller named by NETSIM_CCA (gcc or copa) over
// WebRTC. NETSIM_FEEDBACK is twcc (default) or ccfb, NETSIM_FB_INTERVAL the
// receiver's feedback interval, such as 20ms. NETSIM_SEED seeds the encoder.
// NETSIM_RATE_SMOOTHING overrides the cca/pion target rate EWMA weight.
// The value match-roq selects the weight with RoQ's nominal half-life.
func TestWebRTCCCA(t *testing.T) {
	name := os.Getenv("NETSIM_CCA")
	if name == "" {
		t.Skip("NETSIM_CCA not set")
	}
	fb := webrtc.FeedbackTWCC
	if os.Getenv("NETSIM_FEEDBACK") == "ccfb" {
		fb = webrtc.FeedbackCCFB
	}
	testWebRTC(t, fb, name)
}

func testWebRTC(t *testing.T, fb webrtc.Feedback, ccaName string) {
	var interval time.Duration
	seed := int64(1)
	if v := os.Getenv("NETSIM_SEED"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		require.NoError(t, err)
		seed = n
	}
	if v := os.Getenv("NETSIM_FB_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		require.NoError(t, err)
		interval = d
	}
	var senderOpts []webrtc.SenderOption
	if ccaName != "" {
		switch v := os.Getenv("NETSIM_RATE_SMOOTHING"); v {
		case "match-roq":
			if interval <= 0 {
				// TWCC and CCFB use 100 ms by default.
				interval = 100 * time.Millisecond
			}
			alpha := roq.RateSmoothingWeight(interval)
			t.Logf("feedback interval %v, matched target rate weight %g", interval, alpha)
			senderOpts = append(senderOpts, webrtc.WithRateSmoothing(alpha))
		case "":
		default:
			alpha, err := strconv.ParseFloat(v, 64)
			require.NoError(t, err)
			require.True(t, alpha > 0 && alpha <= 1, "NETSIM_RATE_SMOOTHING must be in (0, 1]")
			senderOpts = append(senderOpts, webrtc.WithRateSmoothing(alpha))
		}
	}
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
						webrtc.WithReceiverFeedbackInterval(interval),
						webrtc.WithReceiverRecorder(rec))
					assert.NoError(t, err)
				})
				gen, err := syncodec.NewStatisticalGenerator(append([]syncodec.Option{
					syncodec.WithInitialTargetBitrate(1_000_000),
					syncodec.WithSeed(seed),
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
				opts := []webrtc.SenderOption{
					webrtc.WithFeedback(fb),
					webrtc.WithTargetBitrateHandler(logTargetBitrate),
					webrtc.WithRecorder(rec),
				}
				opts = append(opts, senderOpts...)
				if ccaName != "" {
					tr := newCCATracer(t)
					defer tr.Close()
					opts = append(opts, webrtc.WithCCA(ccaName, tr))
				}
				assert.NoError(t, webrtc.RunSender(ctx, senderConn, senderSig, gen, tc.duration, opts...))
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
