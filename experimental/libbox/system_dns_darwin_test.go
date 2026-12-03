//go:build darwin

package libbox

import (
	"net/netip"
	"strings"
	"testing"
)

func TestReadSystemDNSIPv4Format(t *testing.T) {
	raw := ReadSystemDNSIPv4()
	if raw == "" {
		return
	}
	for _, item := range strings.Split(raw, ",") {
		addr, err := netip.ParseAddr(item)
		if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsLoopback() {
			t.Fatalf("unexpected system DNS entry %q in %q", item, raw)
		}
	}
}
