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
var nextSession atomic.Int64
var generation int64

type session struct {
	proxy         *proxy.Proxy
	physicalIndex int32 // 0 before the first report, -1 while no physical path is usable.
}

func BeginSession() int64 {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	generation++
	return generation
}

func AddSession(p *proxy.Proxy, expectedGeneration int64) (int64, error) {
	sessionsMu.Lock()
	if expectedGeneration != generation {
		sessionsMu.Unlock()
		return 0, fmt.Errorf("VK TURN startup cancelled")
	}
	id := nextSession.Add(1)
	sessions[id] = &session{proxy: p}
	sessionsMu.Unlock()
	return id, nil
}

// UpdateSessionPath restarts old transport connections when a physical route becomes usable.
func UpdateSessionPath(id int64, interfaceIndex int32) bool {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	s := sessions[id]
	if s == nil {
		return false
	}
	previous := s.physicalIndex
	s.physicalIndex = interfaceIndex
	if previous == 0 || interfaceIndex <= 0 || previous == interfaceIndex {
		return false
	}
	s.proxy.OnPathUp()
	return true
}

func StopSession(id int64) {
	sessionsMu.Lock()
	s := sessions[id]
	delete(sessions, id)
	sessionsMu.Unlock()
	if s != nil {
		s.proxy.StopWithTimeout(3 * time.Second)
	}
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

// CancelSessions also cancels bootstrap before its handle has reached Swift.
func CancelSessions() {
	sessionsMu.Lock()
	generation++
	ids := make([]int64, 0, len(sessions))
	for id := range sessions {
		ids = append(ids, id)
	}
	sessionsMu.Unlock()
	for _, id := range ids {
		StopSession(id)
	}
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
