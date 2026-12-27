package reply

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// A request that never ends must not hold its connection, whether or not anyone reads it. A
// slow answer must not be cut off by the limit for reading.
func TestReadingEndsButAnsweringMayTakeLonger(t *testing.T) {
	for name, test := range map[string]struct {
		address string
		body    string
		status  int
	}{
		"a whole request":           {"/", `{"name":"x"}`, http.StatusOK},
		"a request that never ends": {"/", `{"name":`, http.StatusBadRequest},
		"a refused one":             {"/refused", `{"name":`, http.StatusUnauthorized},
	} {
		synctest.Test(t, func(t *testing.T) {
			browser, connection := net.Pipe()
			mux := http.NewServeMux()
			mux.HandleFunc("/", answerSlowly)
			mux.HandleFunc("/refused", func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(http.StatusUnauthorized)
			})
			server := &http.Server{Handler: LimitReading(mux)}
			listener := &oneConnection{connection: connection, closed: make(chan struct{})}
			go server.Serve(listener)
			defer func() {
				server.Close()
				browser.Close()
				// The server gives a connection a moment before it closes it.
				time.Sleep(time.Second)
			}()

			go fmt.Fprintf(browser, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", test.address, len(`{"name":"x"}`), test.body)
			started := time.Now()
			response, err := http.ReadResponse(bufio.NewReader(browser), nil)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			response.Body.Close()
			if response.StatusCode != test.status || time.Since(started) > 4*readTimeout {
				t.Errorf("%s got %d after %s", name, response.StatusCode, time.Since(started))
			}
		})
	}
}

func answerSlowly(writer http.ResponseWriter, request *http.Request) {
	var value map[string]string
	if !Read(writer, request, &value) {
		return
	}
	select {
	case <-time.After(3 * readTimeout):
		writer.WriteHeader(http.StatusOK)
	case <-request.Context().Done():
		writer.WriteHeader(http.StatusGone)
	}
}

type oneConnection struct {
	connection net.Conn
	closed     chan struct{}
}

func (listener *oneConnection) Accept() (net.Conn, error) {
	if connection := listener.connection; connection != nil {
		listener.connection = nil
		return connection, nil
	}
	<-listener.closed
	return nil, net.ErrClosed
}

func (listener *oneConnection) Close() error {
	select {
	case <-listener.closed:
	default:
		close(listener.closed)
	}
	return nil
}

func (*oneConnection) Addr() net.Addr { return &net.IPAddr{} }

func TestReadWorksWithoutAConnection(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
	if Read(recorder, request, &struct{}{}) || recorder.Code != http.StatusBadRequest {
		t.Errorf("an empty request answered %d", recorder.Code)
	}
}
