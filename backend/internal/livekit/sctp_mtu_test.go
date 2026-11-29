// cspell:words runbook vnet
package livekit

import (
	"bytes"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/transport/v5/vnet"
	"github.com/pion/webrtc/v4"
)

// ipv6MinMTU is the largest IP packet Cloud Run's IPv6 egress carries, and
// ipv6UDPHeaders the bytes an IPv6 and a UDP header add to a datagram.
const (
	ipv6MinMTU     = 1280
	ipv6UDPHeaders = 40 + 8
)

// The agent's data messages must cross a path that drops IPv6 packets over
// 1,280 bytes: kodama-api on Cloud Run reaches LiveKit Cloud over IPv6, and
// that path carries no more (lk-data-probe, 28 Nov 2026). With pion/webrtc
// v4.2.12 every SCTP packet of a split message was 1,200 bytes, 1,285 as
// IPv6, so the agent's messages over about 1,150 bytes never arrived and the
// reliable channel stalled behind them (runbook §2.1). pion/webrtc v4.2.20
// and later, with sctp v1.11 and later, send at most 1,188-byte SCTP packets.
// This fails if a dependency change brings bigger ones back.
func TestDataChannelFitsIPv6MinimumMTU(t *testing.T) {
	wan, err := vnet.NewRouter(&vnet.RouterConfig{CIDR: "1.2.3.0/24", LoggerFactory: logging.NewDefaultLoggerFactory()})
	if err != nil {
		t.Fatal(err)
	}
	var largest atomic.Int64
	wan.AddChunkFilter(func(c vnet.Chunk) bool {
		n := len(c.UserData())
		for {
			old := largest.Load()
			if int64(n) <= old || largest.CompareAndSwap(old, int64(n)) {
				break
			}
		}
		return n+ipv6UDPHeaders <= ipv6MinMTU
	})
	peer := func(ip string) *webrtc.PeerConnection {
		nw, err := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{ip}})
		if err != nil {
			t.Fatal(err)
		}
		if err := wan.AddNet(nw); err != nil {
			t.Fatal(err)
		}
		var se webrtc.SettingEngine
		se.SetNet(nw)
		se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
		pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pc.Close() })
		return pc
	}
	if err := wan.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wan.Stop() })
	agent, sfu := peer("1.2.3.4"), peer("1.2.3.5")

	// The sizes the agent sends: single packets near the old limit, split
	// messages, and a LiveKit text stream chunk (15,000 bytes).
	sizes := []int{1100, 1150, 1194, 1200, 3000, 6000, 15000, 16000}
	payload := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte((i*7 + n) % 251)
		}
		return b
	}
	var mu sync.Mutex
	got := map[int]bool{}
	all := make(chan struct{})
	sfu.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(m webrtc.DataChannelMessage) {
			mu.Lock()
			defer mu.Unlock()
			if !bytes.Equal(m.Data, payload(len(m.Data))) {
				t.Errorf("message of %d bytes arrived corrupt", len(m.Data))
			}
			got[len(m.Data)] = true
			if len(got) == len(sizes) {
				close(all)
			}
		})
	})
	dc, err := agent.CreateDataChannel("_reliable", nil)
	if err != nil {
		t.Fatal(err)
	}
	dc.OnOpen(func() {
		for _, n := range sizes {
			if err := dc.Send(payload(n)); err != nil {
				t.Errorf("send %d bytes: %v", n, err)
			}
		}
	})

	offer, err := agent.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(agent)
	if err := agent.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	if err := sfu.SetRemoteDescription(*agent.LocalDescription()); err != nil {
		t.Fatal(err)
	}
	answer, err := sfu.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered = webrtc.GatheringCompletePromise(sfu)
	if err := sfu.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	<-gathered
	if err := agent.SetRemoteDescription(*sfu.LocalDescription()); err != nil {
		t.Fatal(err)
	}

	select {
	case <-all:
	case <-time.After(15 * time.Second):
		mu.Lock()
		defer mu.Unlock()
		var lost []int
		for _, n := range sizes {
			if !got[n] {
				lost = append(lost, n)
			}
		}
		t.Fatalf("messages of %v bytes never arrived: largest UDP datagram %d bytes, %d as IPv6, path limit %d",
			lost, largest.Load(), largest.Load()+ipv6UDPHeaders, ipv6MinMTU)
	}
	t.Logf("largest UDP datagram %d bytes, %d as IPv6", largest.Load(), largest.Load()+ipv6UDPHeaders)
}
