//go:build !darwin

package libbox

// ReadSystemDNSIPv4 returns comma-separated system DNS IPv4 servers on Darwin.
func ReadSystemDNSIPv4() string {
	return ""
}
