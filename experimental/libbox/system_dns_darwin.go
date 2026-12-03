//go:build darwin

package libbox

/*
#cgo LDFLAGS: -lresolv
#include <arpa/inet.h>
#include <netinet/in.h>
#include <resolv.h>
#include <stdlib.h>
#include <string.h>

static int read_darwin_dns_ipv4(char out[][INET_ADDRSTRLEN], int max_servers) {
	struct __res_9_state state;
	memset(&state, 0, sizeof(state));
	if (res_9_ninit(&state) != 0) {
		return 0;
	}
	union res_9_sockaddr_union addrs[16];
	int cap = max_servers;
	if (cap > 16) {
		cap = 16;
	}
	int count = res_9_getservers(&state, addrs, cap);
	int written = 0;
	for (int i = 0; i < count && written < cap; i++) {
		if (addrs[i].sin.sin_family != AF_INET) {
			continue;
		}
		if (inet_ntop(AF_INET, &addrs[i].sin.sin_addr, out[written], INET_ADDRSTRLEN) != NULL) {
			written++;
		}
	}
	res_9_ndestroy(&state);
	return written;
}
*/
import "C"

import (
	"net/netip"
	"strings"
)

// ReadSystemDNSIPv4 returns comma-separated IPv4 system DNS addresses from
// libresolv on Darwin platforms (iOS/macOS), excluding invalid/loopback entries.
func ReadSystemDNSIPv4() string {
	var buf [16][C.INET_ADDRSTRLEN]C.char
	n := int(C.read_darwin_dns_ipv4(&buf[0], 16))
	if n <= 0 {
		return ""
	}
	seen := make(map[string]struct{}, n)
	servers := make([]string, 0, n)
	for i := 0; i < n && i < len(buf); i++ {
		raw := strings.TrimSpace(C.GoString(&buf[i][0]))
		if raw == "" {
			continue
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsLoopback() {
			continue
		}
		canonical := addr.String()
		if _, ok := seen[canonical]; ok {
			continue
		}
		seen[canonical] = struct{}{}
		servers = append(servers, canonical)
	}
	return strings.Join(servers, ",")
}
