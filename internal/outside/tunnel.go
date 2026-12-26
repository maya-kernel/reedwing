package outside

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"
)

const (
	askReadyEvery = 2 * time.Second
	readyTimeout  = 2 * time.Second
	firstWait     = 2 * time.Second
	longestWait   = time.Minute
	// After being connected this long, a failure counts as the first one again.
	stableAfter  = time.Minute
	exitPatience = 5 * time.Second
	maxLogLine   = 1 << 20

	stoppedMessage = "The tunnel stopped unexpectedly. It keeps trying."
)

// Connection is how far the tunnel is.
type Connection string

const (
	TunnelOff       Connection = "off"
	TunnelStarting  Connection = "starting"
	TunnelConnected Connection = "connected"
	TunnelRetrying  Connection = "retrying"
	TunnelFailed    Connection = "failed"
)

// Status says how the tunnel is doing.
type Status struct {
	Connection Connection `json:"connection"`
	// Problem says in words why it isn't connected, or is empty.
	Problem string `json:"problem"`
}

// tunnel runs cloudflared, and starts it again when it stops. start and stop must not run at
// the same time.
type tunnel struct {
	program   string
	askEvery  time.Duration
	firstWait time.Duration
	client    *http.Client

	token  string
	cancel context.CancelFunc
	work   sync.WaitGroup

	mutex  sync.Mutex
	status Status
}

func newTunnel(program string) *tunnel {
	return &tunnel{
		program:   program,
		askEvery:  askReadyEvery,
		firstWait: firstWait,
		client:    &http.Client{Timeout: readyTimeout},
		status:    Status{Connection: TunnelOff},
	}
}

func (tunnel *tunnel) currentStatus() Status {
	tunnel.mutex.Lock()
	defer tunnel.mutex.Unlock()
	return tunnel.status
}

func (tunnel *tunnel) setStatus(connection Connection, problem string) {
	tunnel.mutex.Lock()
	defer tunnel.mutex.Unlock()
	tunnel.status = Status{Connection: connection, Problem: problem}
}

// start does nothing when the same tunnel runs already.
func (tunnel *tunnel) start(token string) {
	if tunnel.cancel != nil && tunnel.token == token && tunnel.currentStatus().Connection != TunnelFailed {
		return
	}
	tunnel.stop()

	ctx, cancel := context.WithCancel(context.Background())
	tunnel.token, tunnel.cancel = token, cancel
	tunnel.setStatus(TunnelStarting, "")
	tunnel.work.Go(func() { tunnel.keepRunning(ctx, token) })
}

// stop returns when cloudflared is gone.
func (tunnel *tunnel) stop() {
	if tunnel.cancel == nil {
		return
	}
	tunnel.cancel()
	tunnel.work.Wait()
	tunnel.token, tunnel.cancel = "", nil
	tunnel.setStatus(TunnelOff, "")
}

func (tunnel *tunnel) keepRunning(ctx context.Context, token string) {
	wait := tunnel.firstWait
	for {
		run, err := tunnel.runOnce(ctx, token)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Error("could not start the tunnel", "error", err)
			tunnel.setStatus(TunnelFailed, startProblem(err))
			return
		}

		if run.wasStable {
			wait = tunnel.firstWait
		}
		slog.Warn("the tunnel stopped, starting it again", "problem", run.problem, "wait", wait)
		tunnel.setStatus(TunnelRetrying, run.problem)
		if !pause(ctx, wait) {
			return
		}
		wait = min(2*wait, longestWait)
	}
}

func startProblem(err error) string {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return "The tunnel program isn't part of this install. Start Reedwing with Docker."
	}
	return "The tunnel could not start."
}

// pause returns false when the context ended first.
func pause(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

type finishedRun struct {
	problem   string
	wasStable bool
}

// runOnce returns when cloudflared has stopped, or an error when it can't even start.
func (tunnel *tunnel) runOnce(ctx context.Context, token string) (finishedRun, error) {
	readyAddress, err := freeAddress()
	if err != nil {
		return finishedRun{}, err
	}
	command := exec.CommandContext(ctx, tunnel.program,
		"tunnel", "--no-autoupdate", "--loglevel", "info", "--metrics", readyAddress, "run")
	// Everyone on this computer can read a command line, so the token goes another way.
	// Nothing else of Reedwing's environment is passed on.
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "TUNNEL_TOKEN=" + token}
	command.Cancel = func() error { return askToExit(command.Process) }
	command.WaitDelay = exitPatience
	output, err := command.StderrPipe()
	if err != nil {
		return finishedRun{}, err
	}
	if err := command.Start(); err != nil {
		return finishedRun{}, err
	}

	log := &errorLog{}
	watching, stopWatching := context.WithCancel(ctx)
	var connectedSince time.Time
	var watch sync.WaitGroup
	watch.Go(func() { connectedSince = tunnel.watch(watching, "http://"+readyAddress+"/ready", log) })

	log.read(output)
	exitErr := command.Wait()
	stopWatching()
	watch.Wait()
	slog.Debug("cloudflared stopped", "error", exitErr)

	problem := log.problem()
	if problem == "" {
		problem = stoppedMessage
	}
	wasStable := !connectedSince.IsZero() && time.Since(connectedSince) >= stableAfter
	return finishedRun{problem: problem, wasStable: wasStable}, nil
}

func askToExit(process *os.Process) error {
	if err := process.Signal(syscall.SIGTERM); err != nil {
		// Windows has no such signal.
		return process.Kill()
	}
	return nil
}

// watch asks cloudflared whether it is connected. It returns since when it was at the end, or
// no time.
func (tunnel *tunnel) watch(ctx context.Context, readyURL string, log *errorLog) (connectedSince time.Time) {
	for pause(ctx, tunnel.askEvery) {
		isReady, err := tunnel.isReady(ctx, readyURL)
		if err != nil {
			// It isn't listening yet, or not any more.
			continue
		}

		problem := log.problem()
		wasConnected := !connectedSince.IsZero()
		switch {
		case isReady && !wasConnected:
			slog.Info("the tunnel is connected")
			connectedSince = time.Now()
			tunnel.setStatus(TunnelConnected, "")
		case !isReady && wasConnected:
			connectedSince = time.Time{}
			tunnel.setStatus(TunnelRetrying, "Reconnecting to Cloudflare.")
		case !isReady && problem != "":
			// cloudflared keeps trying by itself.
			tunnel.setStatus(TunnelRetrying, problem)
		}
	}
	return connectedSince
}

func (tunnel *tunnel) isReady(ctx context.Context, readyURL string) (bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, readyURL, nil)
	if err != nil {
		return false, err
	}
	response, err := tunnel.client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK, nil
}

// freeAddress finds a port only this computer can reach.
func freeAddress() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer listener.Close()
	return listener.Addr().String(), nil
}

// errorLog remembers the last error cloudflared wrote.
type errorLog struct {
	mutex sync.Mutex
	last  string
}

var (
	errorLine      = regexp.MustCompile(`\b(ERR|FTL)\b`)
	refusedLine    = regexp.MustCompile(`(?i)unauthorized|invalid tunnel secret|invalid token|tunnel not found|failed to get tunnel|failed to unmarshal|provided tunnel token is not valid`)
	noInternetLine = regexp.MustCompile(`(?i)no such host|lookup .* on|dial tcp|failed to dial|i/o timeout|network is unreachable|connection refused|context deadline exceeded|tls handshake`)
)

// read returns when the program closes its output.
func (log *errorLog) read(output io.Reader) {
	lines := bufio.NewScanner(output)
	lines.Buffer(nil, maxLogLine)
	for lines.Scan() {
		if errorLine.MatchString(lines.Text()) {
			log.mutex.Lock()
			log.last = lines.Text()
			log.mutex.Unlock()
		}
	}
	// A line too long to read must not block the program.
	io.Copy(io.Discard, output)
}

// problem puts the last error in words for the host.
func (log *errorLog) problem() string {
	log.mutex.Lock()
	defer log.mutex.Unlock()
	switch {
	case log.last == "":
		return ""
	case refusedLine.MatchString(log.last):
		return "Cloudflare refused this token. Copy it again from the tunnel's page in Cloudflare."
	case noInternetLine.MatchString(log.last):
		return "Reedwing can't reach Cloudflare. Check the internet connection. It keeps trying."
	default:
		return stoppedMessage
	}
}
