package stations

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

const (
	connectTimeout = 10 * time.Second
	headerTimeout  = 10 * time.Second
)

var errPrivateAddress = errors.New("the station isn't on the internet")

// Shared by carriers' customers, so it isn't public either.
var carrierRange = netip.MustParsePrefix("100.64.0.0/10")

// publicOnly makes a client that can't be sent to machines on the home network. Anyone
// can add an address to the directory, so each connection is checked, redirects too.
func publicOnly() *http.Client {
	dialer := &net.Dialer{Timeout: connectTimeout, Control: refusePrivate}
	return &http.Client{Transport: &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   connectTimeout,
		ResponseHeaderTimeout: headerTimeout,
	}}
}

func refusePrivate(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !isPublic(target.Addr().Unmap()) {
		return errPrivateAddress
	}
	return nil
}

func isPublic(address netip.Addr) bool {
	return address.IsGlobalUnicast() && !address.IsPrivate() && !carrierRange.Contains(address)
}
