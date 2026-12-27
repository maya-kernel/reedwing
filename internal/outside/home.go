package outside

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// carrierNetwork is what private networks such as Tailscale use.
var carrierNetwork = netip.MustParsePrefix("100.64.0.0/10")

// proxyHeaders are what proxies and tunnels add to the requests they pass on.
var proxyHeaders = []string{
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "Cf-Connecting-Ip",
}

// IsFromHome says whether a request came straight to this computer, at an address that only
// works at home. The admin page answers others only when the host lets it.
func IsFromHome(request *http.Request) bool {
	return !isForwarded(request) && isHomeName(hostName(request.Host))
}

func isForwarded(request *http.Request) bool {
	for _, header := range proxyHeaders {
		if request.Header.Get(header) != "" {
			return true
		}
	}
	return false
}

func hostName(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// isHomeName refuses every name that could be a domain on the internet.
func isHomeName(name string) bool {
	if address, err := netip.ParseAddr(name); err == nil {
		address = address.Unmap()
		return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast() || carrierNetwork.Contains(address)
	}
	return name != "" && (!strings.Contains(name, ".") || strings.HasSuffix(name, ".local"))
}
