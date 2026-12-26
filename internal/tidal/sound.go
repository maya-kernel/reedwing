package tidal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maya-kernel/reedwing/internal/mp4"
)

const (
	pieceTimeout  = 20 * time.Second
	maxPieceBytes = 16 << 20
	maxStartBytes = 1 << 20

	// Tidal can take a quarter of a second for each piece of a song that was not played nearby
	// lately. The questions are tiny and share one connection, so nearly all go out together.
	sizesAtOnce = 100
	// Someone who jumps ahead waits until everything before that place is there.
	piecesAtOnce = 16
	maxTries     = 2
)

var errPiece = errors.New("a piece of the song is wrong")

// sound joins the pieces of a song into an ordinary FLAC file. It asks for the next ones
// while one is being read.
type sound struct {
	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup

	// queue has the pieces in order. Each arrives in a channel of its own.
	queue   chan chan piece
	current []byte
}

type piece struct {
	sound []byte
	err   error
}

// openSound returns the song and its size. Reading stops when the context ends.
func openSound(ctx context.Context, client *http.Client, song manifest) (io.ReadCloser, int64, error) {
	var start []byte
	var startErr error
	var asking sync.WaitGroup
	asking.Go(func() { start, startErr = fetchStart(ctx, client, song.start) })
	fragments, size, err := measure(ctx, client, song.pieces)
	asking.Wait()
	if err := errors.Join(err, startErr); err != nil {
		return nil, 0, err
	}

	ctx, stop := context.WithCancel(ctx)
	opened := &sound{ctx: ctx, stop: stop, queue: make(chan chan piece, piecesAtOnce), current: start}
	opened.running.Go(func() { opened.fetchAll(client, song.pieces, fragments) })
	return opened, int64(len(start)) + size, nil
}

func (sound *sound) Read(buffer []byte) (int, error) {
	for len(sound.current) == 0 {
		next, isThere := <-sound.queue
		if !isThere {
			return 0, sound.end()
		}
		arrived := <-next
		if arrived.err != nil {
			return 0, arrived.err
		}
		sound.current = arrived.sound
	}
	count := copy(buffer, sound.current)
	sound.current = sound.current[count:]
	return count, nil
}

func (sound *sound) Close() error {
	sound.stop()
	sound.running.Wait()
	return nil
}

// end tells the end of the song from being stopped before it.
func (sound *sound) end() error {
	if err := sound.ctx.Err(); err != nil {
		return err
	}
	return io.EOF
}

// fetchAll begins with one piece and asks for more at once as they arrive. On a slow line
// the first ones would otherwise have to share it with many others.
func (sound *sound) fetchAll(client *http.Client, addresses []string, fragments []mp4.Fragment) {
	defer close(sound.queue)
	arrivals := make([]chan struct{}, len(addresses))
	for position, address := range addresses {
		if position > 0 && !sound.waitFor(arrivals[max((position-1)/2, position-piecesAtOnce)]) {
			return
		}

		next := make(chan piece, 1)
		select {
		case sound.queue <- next:
		case <-sound.ctx.Done():
			return
		}
		arrivals[position] = make(chan struct{})
		sound.running.Go(func() {
			defer close(arrivals[position])
			content, err := fetchPiece(sound.ctx, client, address, fragments[position])
			next <- piece{content, err}
		})
	}
}

// waitFor returns false when the song was stopped.
func (sound *sound) waitFor(arrival <-chan struct{}) bool {
	select {
	case <-arrival:
		return sound.ctx.Err() == nil
	case <-sound.ctx.Done():
		return false
	}
}

func fetchStart(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	content, _, err := fetch(ctx, client, address, "", maxStartBytes)
	if err != nil {
		return nil, err
	}
	return mp4.FlacStart(content)
}

// measure asks for the first bytes of every piece, because their sizes are written nowhere.
func measure(ctx context.Context, client *http.Client, addresses []string) ([]mp4.Fragment, int64, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	fragments := make([]mp4.Fragment, len(addresses))
	slots := make(chan struct{}, sizesAtOnce)
	var asking sync.WaitGroup
	for position, address := range addresses {
		slots <- struct{}{}
		asking.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			fragment, err := measurePiece(ctx, client, address)
			if err != nil {
				cancel(err)
			}
			fragments[position] = fragment
		})
	}
	asking.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, 0, err
	}

	var total int64
	for _, fragment := range fragments {
		total += fragment.SoundBytes
	}
	return fragments, total, nil
}

func measurePiece(ctx context.Context, client *http.Client, address string) (mp4.Fragment, error) {
	firstBytes := fmt.Sprintf("bytes=0-%d", mp4.FragmentHeaderBytes-1)
	header, size, err := fetch(ctx, client, address, firstBytes, mp4.FragmentHeaderBytes)
	if err != nil {
		return mp4.Fragment{}, err
	}
	if size > maxPieceBytes {
		return mp4.Fragment{}, errPiece
	}
	return mp4.ReadFragment(header, size)
}

func fetchPiece(ctx context.Context, client *http.Client, address string, fragment mp4.Fragment) ([]byte, error) {
	var err error
	for range maxTries {
		var content []byte
		content, _, err = fetch(ctx, client, address, "", maxPieceBytes)
		if err == nil {
			return fragment.SoundIn(content)
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, err
}

// fetch returns what is at an address, or only a range of it, and the size of the whole.
// Errors don't say the address: it works like a key.
func fetch(ctx context.Context, client *http.Client, address, wanted string, maxBytes int64) ([]byte, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, pieceTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, errPiece
	}
	expected := http.StatusOK
	if wanted != "" {
		request.Header.Set("Range", wanted)
		expected = http.StatusPartialContent
	}

	response, err := client.Do(request)
	if err != nil {
		return nil, 0, fmt.Errorf("ask for a piece: %w", errors.Unwrap(err))
	}
	defer response.Body.Close()
	if response.StatusCode != expected {
		return nil, 0, fmt.Errorf("%w: Tidal answered %d", errPiece, response.StatusCode)
	}

	content, err := io.ReadAll(http.MaxBytesReader(nil, response.Body, maxBytes))
	if err != nil {
		return nil, 0, fmt.Errorf("read a piece: %w", err)
	}
	if wanted == "" {
		return content, int64(len(content)), nil
	}
	_, whole, _ := strings.Cut(response.Header.Get("Content-Range"), "/")
	size, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: its size is missing", errPiece)
	}
	return content, size, nil
}
