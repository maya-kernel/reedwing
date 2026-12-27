package outside

import (
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

// An IPv6 connection usually gets this many bits of addresses for itself.
const ipv6NetworkBits = 64

// Visitor tells visitors from outside apart, for limits. It uses the address that the host's
// proxy or tunnel added last: everything before it comes from the visitor, who may make it up.
func Visitor(request *http.Request) string {
	reported := lastValue(request, "X-Forwarded-For")
	if withPort, err := netip.ParseAddrPort(reported); err == nil {
		return networkOf(withPort.Addr())
	}
	if address, err := netip.ParseAddr(strings.Trim(reported, "[]")); err == nil {
		return networkOf(address)
	}
	// Visitors who can't be told apart share one limit.
	return "unknown"
}

func networkOf(address netip.Addr) string {
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String()
	}
	return netip.PrefixFrom(address, ipv6NetworkBits).Masked().String()
}

// IsPrivateVisit says whether a request came in at the checked address, and with HTTPS all the
// way to the host's proxy or tunnel.
func (access *Access) IsPrivateVisit(request *http.Request) bool {
	address, err := url.Parse(access.Address())
	return err == nil && address.Scheme == "https" && isEncrypted(request) &&
		address.Hostname() == hostName(request.Host)
}

func isEncrypted(request *http.Request) bool {
	return strings.EqualFold(lastValue(request, "X-Forwarded-Proto"), "https")
}

// lastValue returns what the nearest proxy put into a header that others may have filled too.
func lastValue(request *http.Request, header string) string {
	values := strings.Split(strings.Join(request.Header.Values(header), ","), ",")
	return strings.TrimSpace(values[len(values)-1])
}
