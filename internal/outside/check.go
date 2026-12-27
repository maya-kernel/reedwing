package outside

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/maya-kernel/reedwing/internal/reply"
)

// Reedwing asks for <address>/outside/check/<random text> through the internet, and expects
// that text signed with its own secret. So a proxy that leads somewhere else can't pass.
const (
	// CheckPattern is where AnswerCheck belongs.
	CheckPattern = "GET " + checkPath + "{text}"

	checkPath        = "/outside/check/"
	checkHeader      = "X-Reedwing-Check"
	checkPurpose     = "outside-check:"
	checkTimeout     = 10 * time.Second
	maxAnswerBytes   = 64 << 10
	maxAddressLength = 512

	// Cloudflare answers this when it has nowhere to send a request.
	statusNoOrigin = 530
)

type problem string

const (
	problemAddress     problem = "address"
	problemDNS         problem = "dns"
	problemUnreachable problem = "unreachable"
	problemCertificate problem = "certificate"
	problemTunnelDown  problem = "tunnel down"
	problemNotRouted   problem = "not routed"
	problemProxy       problem = "proxy"
	problemOtherServer problem = "other server"
	problemRedirect    problem = "redirect"
	problemHidden      problem = "hidden visitors"
	problemNoHTTPS     problem = "no https"
	problemNotPrivate  problem = "not private"
)

var (
	checkText     = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)
	addressScheme = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*://`)
	tunnelIsDown  = regexp.MustCompile(`(?i)1033|tunnel`)
	defaultPorts  = map[string]string{"http": "80", "https": "443"}
)

func newCheckClient() *http.Client {
	return &http.Client{
		Timeout:       checkTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		// A kept connection would hide a change of the DNS record.
		Transport: &http.Transport{DisableKeepAlives: true, ForceAttemptHTTP2: true},
	}
}

// AnswerCheck proves that an address leads here. Anyone may ask.
func (access *Access) AnswerCheck(writer http.ResponseWriter, request *http.Request) {
	text := request.PathValue("text")
	if !checkText.MatchString(text) {
		reply.Error(writer, http.StatusNotFound, "not_found", "There is nothing here.")
		return
	}
	writer.Header().Set(checkHeader, "1")
	reply.JSON(writer, http.StatusOK, checkAnswer{
		Proof:       access.sign(text),
		IsForwarded: isForwarded(request),
		IsPrivate:   access.IsPrivateVisit(request),
	})
}

type checkAnswer struct {
	Proof string `json:"proof"`
	// IsForwarded tells visitors of this address from people at home. Without it, anyone who
	// makes up a home address as the host would get the admin page.
	IsForwarded bool `json:"isForwarded"`
	// IsPrivate says whether the admin page could trust a visit like this one.
	IsPrivate bool `json:"isPrivate"`
}

func (access *Access) sign(text string) string {
	signer := hmac.New(sha256.New, access.current().Secret)
	io.WriteString(signer, checkPurpose+text)
	return base64.RawURLEncoding.EncodeToString(signer.Sum(nil))
}

// ask returns what is wrong with an address, or nothing.
func (access *Access) ask(ctx context.Context, origin string) problem {
	_, problem := access.readAnswer(ctx, origin)
	return problem
}

// askForPrivacy returns why the admin page can't be opened at an address, or nothing.
func (access *Access) askForPrivacy(ctx context.Context, origin string) problem {
	if !strings.HasPrefix(origin, "https://") {
		return problemNoHTTPS
	}
	answer, problem := access.readAnswer(ctx, origin)
	if problem == "" && !answer.IsPrivate {
		return problemNotPrivate
	}
	return problem
}

func (access *Access) readAnswer(ctx context.Context, origin string) (checkAnswer, problem) {
	text := rand.Text()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+checkPath+text, nil)
	if err != nil {
		return checkAnswer{}, problemAddress
	}
	request.Header.Set("User-Agent", "Reedwing")
	response, err := access.client.Do(request)
	if err != nil {
		return checkAnswer{}, connectionProblem(err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswerBytes))
	if err != nil {
		return checkAnswer{}, problemUnreachable
	}
	if problem := statusProblem(response, body); problem != "" {
		return checkAnswer{}, problem
	}
	var answer checkAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return checkAnswer{}, problemOtherServer
	}
	if !hmac.Equal([]byte(answer.Proof), []byte(access.sign(text))) {
		return checkAnswer{}, problemOtherServer
	}
	if !answer.IsForwarded {
		return checkAnswer{}, problemHidden
	}
	return answer, ""
}

func connectionProblem(err error) problem {
	var dnsError *net.DNSError
	if errors.As(err, &dnsError) {
		return problemDNS
	}
	// Not every TLS error has a type of its own, but all of them say so.
	if strings.Contains(err.Error(), "tls: ") || strings.Contains(err.Error(), "x509: ") {
		return problemCertificate
	}
	return problemUnreachable
}

func statusProblem(response *http.Response, body []byte) problem {
	switch status := response.StatusCode; {
	case status >= 300 && status < 400:
		return problemRedirect
	case status == statusNoOrigin:
		if tunnelIsDown.Match(body) {
			return problemTunnelDown
		}
		return problemNotRouted
	case status == http.StatusNotFound && isFromCloudflare(response) && response.Header.Get(checkHeader) == "":
		return problemNotRouted
	case status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout:
		return problemProxy
	default:
		return ""
	}
}

func isFromCloudflare(response *http.Response) bool {
	return strings.EqualFold(response.Header.Get("Server"), "cloudflare")
}

func (access *Access) explain(problem problem) string {
	switch problem {
	case problemAddress:
		return "That isn't a web address. Enter a domain such as music.example.com."
	case problemDNS:
		return "That domain doesn't point anywhere yet. Add its DNS record, or wait a few minutes after adding it."
	case problemCertificate:
		return "The domain answered, but its HTTPS certificate isn't valid yet. Your proxy may still be getting one. Try again in a minute."
	case problemTunnelDown:
		return "Cloudflare has no connection from Reedwing for that domain. Check that the tunnel shows Connected, and that the domain belongs to this tunnel."
	case problemNotRouted:
		return fmt.Sprintf("Cloudflare knows the domain but doesn't send it to this tunnel. Add it as a route of the tunnel, with the service http://localhost:%s.", access.port)
	case problemProxy:
		return "The domain answered, but its proxy couldn't reach Reedwing. Check the address it forwards to."
	case problemOtherServer:
		return "That domain reaches a different server, not this one. Check where it points."
	case problemRedirect:
		return "That address redirects somewhere else. Enter the address that opens Reedwing itself."
	case problemHidden:
		return "The domain works, but its proxy hides that visitors come from outside, so they could open this page. Let it send the X-Forwarded-For header, then check again."
	case problemNoHTTPS:
		return "The admin page needs an address with HTTPS. Change your address to one that starts with https://, then try again."
	case problemNotPrivate:
		return "Your proxy doesn't say that visitors use HTTPS. Let it pass on the Host header and send X-Forwarded-Proto, then try again."
	default:
		return "Nothing answered at that domain. Check that it points at this computer and that the router forwards ports 80 and 443."
	}
}

// cleanOrigin makes one form of what the host typed: https unless it says otherwise, and
// without a path.
func cleanOrigin(typed string) (origin string, isAddress bool) {
	typed = strings.TrimSpace(typed)
	if typed == "" || len(typed) > maxAddressLength {
		return "", false
	}
	if !addressScheme.MatchString(typed) {
		typed = "https://" + typed
	}
	parsed, err := url.Parse(typed)
	if err != nil || parsed.User != nil {
		return "", false
	}
	defaultPort, isWeb := defaultPorts[parsed.Scheme]
	host := strings.ToLower(strings.TrimRight(parsed.Hostname(), "."))
	if !isWeb || !strings.Contains(host, ".") {
		return "", false
	}

	origin = parsed.Scheme + "://" + host
	if port := parsed.Port(); port != "" && port != defaultPort {
		origin += ":" + port
	}
	return origin, true
}
