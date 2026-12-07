package vkturn

import (
	"testing"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

func TestCancelledGenerationCannotRegisterLateBootstrap(t *testing.T) {
	generation := BeginSession()
	CancelSessions()
	p := proxy.NewProxy(proxy.Config{NumConns: 1})
	if _, err := AddSession(p, generation); err == nil {
		t.Fatal("bootstrap registered after cancellation")
	}
}

func TestSessionPathUpFollowsThePhysicalInterface(t *testing.T) {
	newSession := func() int64 {
		t.Helper()
		id, err := AddSession(proxy.NewProxy(proxy.Config{NumConns: 1, UseWrapA: true, WrapAPassword: "test"}), BeginSession())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { StopSession(id) })
		return id
	}
	id := newSession()
	for _, step := range []struct {
		description string
		index       int32
		pathUp      bool
	}{
		{"initial Wi-Fi", 16, false},
		{"same Wi-Fi with different DNS", 16, false},
		{"cellular", 3, true},
		{"duplicate cellular", 3, false},
		{"no physical route", -1, false},
		{"still unavailable", -1, false},
		{"cellular restored", 3, true},
		{"back to Wi-Fi", 16, true},
	} {
		if got := UpdateSessionPath(id, step.index); got != step.pathUp {
			t.Errorf("%s: requested restart = %v, want %v", step.description, got, step.pathUp)
		}
	}
	StopSession(id)
	next := newSession()
	if UpdateSessionPath(id, 3) || UpdateSessionPath(next, 16) {
		t.Fatal("a stopped session or a new session's initial path requested a restart")
	}
}

func TestNotifyWakeRejectsRetiredSessionAndGeneration(t *testing.T) {
	g := BeginSession()
	id, err := AddSession(proxy.NewProxy(proxy.Config{NumConns: 1, UseWrapA: true, WrapAPassword: "test"}), g)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopSession(id) })

	if NotifyWake(id+1, g) || NotifyWake(id, g-1) {
		t.Fatal("accepted an old or unknown wake event")
	}
	if !NotifyWake(id, g) {
		t.Fatal("current session did not receive wake event")
	}
	InvalidateSessions()
	if NotifyWake(id, g) {
		t.Fatal("accepted wake event after invalidation")
	}
}

func TestSessionPathSignatureDetectsWiFiRoamingOnSameInterface(t *testing.T) {
	id, err := AddSession(proxy.NewProxy(proxy.Config{NumConns: 1, UseWrapA: true, WrapAPassword: "test"}), BeginSession())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopSession(id) })

	if UpdateSessionPathSignature(id, 16, "192.168.1.1") {
		t.Fatal("initial Wi-Fi report should not trigger restart")
	}
	if UpdateSessionPathSignature(id, 16, "192.168.1.1") {
		t.Fatal("identical Wi-Fi gateway should not trigger restart")
	}
	if !UpdateSessionPathSignature(id, 16, "10.0.0.1") {
		t.Fatal("Wi-Fi roaming to new gateway on same interface index did not trigger restart")
	}
	if UpdateSessionPathSignature(id, 16, "10.0.0.1") {
		t.Fatal("duplicate post-roam report should not trigger restart")
	}
}
