package vkturn

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

var sessionsMu sync.Mutex
var sessions = make(map[int64]*session)
var retiring = make(map[int64]chan struct{})
var nextSession atomic.Int64
var generation int64

type session struct {
	proxy         *proxy.Proxy
	physicalIndex int32  // 0 before the first report, -1 while no physical path is usable.
	pathSignature string // optional gateway/route identity to detect same-interface Wi-Fi roaming.
}

func BeginSession() int64 {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	generation++
	return generation
}

func CancelSessions() {
	sessionsMu.Lock()
	generation++
	active := make([]int64, 0, len(sessions))
	for id := range sessions {
		active = append(active, id)
	}
	sessionsMu.Unlock()
	for _, id := range active {
		StopSession(id)
	}
}

func AddSession(p *proxy.Proxy, expectedGeneration int64) (int64, error) {
	sessionsMu.Lock()
	if expectedGeneration != generation {
		sessionsMu.Unlock()
		return 0, fmt.Errorf("VK TURN startup cancelled")
	}
	id := nextSession.Add(1)
	sessions[id] = &session{proxy: p}
	// The startup sentinel is acquired while registration is locked, so Stop
	// cannot observe an empty WaitGroup before the start goroutine is scheduled.
	p.StartAsync()
	sessionsMu.Unlock()
	return id, nil
}

// UpdateSessionPath restarts old transport connections when a physical route becomes usable.
func UpdateSessionPath(id int64, interfaceIndex int32) bool {
	return UpdateSessionPathSignature(id, interfaceIndex, "")
}

// UpdateSessionPathSignature tracks both interface index and an optional gateway
// signature so Wi-Fi A -> Wi-Fi B roaming on the same interface index (en0)
// also triggers OnPathUp().
func UpdateSessionPathSignature(id int64, interfaceIndex int32, pathSignature string) bool {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	s := sessions[id]
	if s == nil || s.proxy.Stopped() {
		return false
	}
	previous := s.physicalIndex
	previousSig := s.pathSignature
	s.physicalIndex = interfaceIndex
	if interfaceIndex <= 0 {
		s.pathSignature = ""
		return false
	}
	s.pathSignature = pathSignature
	if previous == 0 {
		return false
	}
	sameIndex := previous == interfaceIndex
	sameSignature := pathSignature == "" || previousSig == "" || previousSig == pathSignature
	if sameIndex && sameSignature {
		return false
	}
	s.proxy.OnPathUp()
	return true
}

func StopSession(id int64) {
	sessionsMu.Lock()
	s := sessions[id]
	delete(sessions, id)
	var finished chan struct{}
	if s != nil {
		finished = make(chan struct{})
		retiring[id] = finished
	}
	sessionsMu.Unlock()
	if s != nil {
		go func() {
			s.proxy.Stop()
			sessionsMu.Lock()
			delete(retiring, id)
			close(finished)
			sessionsMu.Unlock()
		}()
		select {
		case <-finished:
		case <-time.After(15 * time.Second):
		}
	}
}

func SessionsStopped() bool {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	return len(sessions) == 0 && len(retiring) == 0
}

func InvalidateSessions() {
	sessionsMu.Lock()
	generation++
	sessionsMu.Unlock()
}

func CheckSession(id, expectedGeneration int64) error {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	s := sessions[id]
	if expectedGeneration != generation || s == nil || s.proxy.Stopped() {
		return fmt.Errorf("VK TURN startup cancelled")
	}
	return nil
}

type Options struct {
	Session int64 `json:"session"`
}

type Outbound struct {
	outbound.Adapter
	proxy *proxy.Proxy
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, "vk-turn-transport", NewOutbound)
}

func NewOutbound(_ context.Context, _ adapter.Router, _ log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	sessionsMu.Lock()
	s := sessions[options.Session]
	sessionsMu.Unlock()
	if s == nil {
		return nil, fmt.Errorf("VK TURN session is not prepared")
	}
	return &Outbound{Adapter: outbound.NewAdapter("vk-turn-transport", tag, []string{N.NetworkUDP}, nil), proxy: s.proxy}, nil
}

func (o *Outbound) DialContext(_ context.Context, network string, _ M.Socksaddr) (net.Conn, error) {
	if network != N.NetworkUDP {
		return nil, fmt.Errorf("VK TURN transport accepts WireGuard UDP packets only")
	}
	return newPacketConn(o.proxy), nil
}

func (o *Outbound) ListenPacket(_ context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	return newPacketConn(o.proxy), nil
}

func SessionStats(id int64) proxy.Stats {
	sessionsMu.Lock()
	s := sessions[id]
	sessionsMu.Unlock()
	if s == nil {
		return proxy.Stats{}
	}
	return s.proxy.GetStats()
}

func SessionError(id int64) string {
	sessionsMu.Lock()
	s := sessions[id]
	sessionsMu.Unlock()
	if s == nil {
		return ""
	}
	return s.proxy.TerminalError()
}

func UpdateBrokerLease(id int64, lease proxy.BrokerLease) error {
	sessionsMu.Lock()
	s := sessions[id]
	sessionsMu.Unlock()
	if s == nil {
		return fmt.Errorf("TURN session %d is not active", id)
	}
	return s.proxy.UpdateBrokerLease(lease)
}

func BrokerHealth(id int64) proxy.BrokerHealthSnapshot {
	sessionsMu.Lock()
	s := sessions[id]
	sessionsMu.Unlock()
	if s == nil {
		return proxy.BrokerHealthSnapshot{}
	}
	return s.proxy.BrokerHealth()
}

// NotifyWake signals a live TURN session that the device woke from sleep so it
// can immediately verify TURN allocation expiry and trigger fast recovery
// without tearing down the TUN/WireGuard interface.
func NotifyWake(id, expectedGeneration int64) bool {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	s := sessions[id]
	if s == nil || expectedGeneration != generation || s.proxy.Stopped() {
		return false
	}
	s.proxy.WakeHealthCheck()
	return true
}
