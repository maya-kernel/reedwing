package outside

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVisitorsAreToldApartByWhatTheProxySaw(t *testing.T) {
	for name, test := range map[string]struct {
		forwardedFor []string
		want         string
	}{
		"one address":           {[]string{"203.0.113.7"}, "203.0.113.7"},
		"made-up ones before":   {[]string{"198.51.100.1, 203.0.113.7"}, "203.0.113.7"},
		"a made-up line before": {[]string{"198.51.100.1", "203.0.113.7"}, "203.0.113.7"},
		"with a port":           {[]string{"203.0.113.7:5000"}, "203.0.113.7"},
		"IPv4 written as IPv6":  {[]string{"::ffff:203.0.113.7"}, "203.0.113.7"},
		"IPv6":                  {[]string{"2001:db8:1:2:3:4:5:6"}, "2001:db8:1:2::/64"},
		"IPv6 with a port":      {[]string{"[2001:db8:1:2::9]:5000"}, "2001:db8:1:2::/64"},
		"no address":            {[]string{"hello"}, "unknown"},
		"an empty last one":     {[]string{"203.0.113.7,"}, "unknown"},
		"nothing":               {nil, "unknown"},
	} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header["X-Forwarded-For"] = test.forwardedFor
		if visitor := Visitor(request); visitor != test.want {
			t.Errorf("%s: the visitor is %q", name, visitor)
		}
	}
}

func TestAVisitIsPrivateOnlyAtTheCheckedAddressWithHTTPS(t *testing.T) {
	access := newAccess(t)
	must(t, access.Choose(ModeProxy))
	visit := func(host string, protocols ...string) bool {
		request := httptest.NewRequest(http.MethodGet, "/admin", nil)
		request.Host = host
		request.Header["X-Forwarded-Proto"] = protocols
		return access.IsPrivateVisit(request)
	}
	if visit("", "https") || visit("music.example.com", "https") {
		t.Error("a visit is private without a checked address")
	}

	must(t, access.change(func(next *kept) { next.Addresses[ModeProxy] = "https://music.example.com" }))
	if !visit("music.example.com", "https") || !visit("Music.Example.com:443", "https") {
		t.Error("a visit at the address isn't private")
	}
	for name, isPrivate := range map[string]bool{
		"another name":       visit("other.example.com", "https"),
		"without HTTPS":      visit("music.example.com", "http"),
		"an unsaid protocol": visit("music.example.com"),
		"a made-up protocol": visit("music.example.com", "https", "http"),
	} {
		if isPrivate {
			t.Errorf("%s counts as private", name)
		}
	}

	must(t, access.change(func(next *kept) { next.Addresses[ModeProxy] = "http://music.example.com" }))
	if visit("music.example.com", "https") {
		t.Error("an address without HTTPS counts as private")
	}
	must(t, access.Choose(ModeOff))
	if access.Address() != "" {
		t.Error("switched off, there is still an address")
	}
}

func TestTheCheckForTheAdminPage(t *testing.T) {
	access := newAccess(t)
	if _, _, err := access.CheckPrivacy(t.Context()); !errors.Is(err, ErrOff) {
		t.Errorf("without a way in, the check gave %v", err)
	}
	must(t, access.Choose(ModeProxy))
	if _, _, err := access.CheckPrivacy(t.Context()); !errors.Is(err, ErrNoAddress) {
		t.Errorf("without an address, the check gave %v", err)
	}

	use := func(address string) { must(t, access.change(func(next *kept) { next.Addresses[ModeProxy] = address })) }
	protocol := "https"
	mux := http.NewServeMux()
	mux.HandleFunc(CheckPattern, access.AnswerCheck)
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		request.Header.Set("X-Forwarded-For", "203.0.113.7")
		request.Header.Set("X-Forwarded-Proto", protocol)
		mux.ServeHTTP(writer, request)
	}))
	defer server.Close()
	access.leadTo(server)
	// The test server's certificate is for example.com.
	access.client.Transport.(*http.Transport).TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig

	for name, test := range map[string]struct{ address, protocol, words string }{
		"all is right":          {"https://example.com", "https", ""},
		"an unsaid protocol":    {"https://example.com", "", "X-Forwarded-Proto"},
		"a visit without HTTPS": {"https://example.com", "http", "X-Forwarded-Proto"},
		"a plain address":       {"http://example.com", "https", "needs an address with HTTPS"},
	} {
		use(test.address)
		protocol = test.protocol
		address, message, err := access.CheckPrivacy(t.Context())
		must(t, err)
		if address != test.address || (test.words == "") != (message == "") || !strings.Contains(message, test.words) {
			t.Errorf("%s: %q says %q", name, address, message)
		}
	}
}
