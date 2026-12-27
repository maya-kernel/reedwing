// Package hls joins a live broadcast that is sent in many small files, as most big
// broadcasters do, into one stream of sound without an end.
package hls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	maxPlaylistBytes = 2 << 20
	maxPieceBytes    = 16 << 20

	// A listener starts this far behind, so the next piece is there in time.
	headStart       = 15 * time.Second
	headStartPieces = 2

	fetchTimeout   = 20 * time.Second
	shortestWait   = time.Second
	longestSilence = time.Minute
	maxLostPieces  = 3
)

var errStopped = errors.New("the station stopped sending")

// Stream is a broadcast without an end. One listener reads it.
type Stream struct {
	ContentType string

	ctx    context.Context
	cancel context.CancelFunc
	client *http.Client
	agent  string

	address string
	waiting []piece
	next    int
	hasEnd  bool
	lost    int

	pieceLength time.Duration
	askedAt     time.Time
	newAt       time.Time
	sound       []byte
}

// Open starts listening. It returns once the first piece is there. The client decides
// which addresses may be asked.
func Open(ctx context.Context, client *http.Client, agent, address string) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	stream := &Stream{ctx: ctx, cancel: cancel, client: client, agent: agent, address: address}
	if err := stream.start(); err != nil {
		cancel()
		return nil, err
	}
	return stream, nil
}

// Close stops listening.
func (stream *Stream) Close() error {
	stream.cancel()
	return nil
}

func (stream *Stream) Read(target []byte) (int, error) {
	for len(stream.sound) == 0 {
		if err := stream.takePiece(); err != nil {
			return 0, err
		}
	}
	count := copy(target, stream.sound)
	stream.sound = stream.sound[count:]
	return count, nil
}

func (stream *Stream) start() error {
	content, base, err := stream.fetch(stream.address, maxPlaylistBytes)
	if err != nil {
		return err
	}
	if versions := versionsIn(string(content), base); len(versions) > 0 {
		stream.address = bestOf(versions).address
		if content, base, err = stream.fetch(stream.address, maxPlaylistBytes); err != nil {
			return err
		}
	}
	first, err := parsePlaylist(string(content), base)
	if err != nil {
		return err
	}
	stream.note(first)
	stream.join(first)
	for stream.ContentType == "" {
		if len(stream.waiting) == 0 {
			return errUnsupported
		}
		if err := stream.takePiece(); err != nil {
			return err
		}
	}
	return nil
}

// join picks the pieces to begin with. A recording is played from its start.
func (stream *Stream) join(current playlist) {
	stream.waiting = current.pieces
	if current.hasEnded {
		return
	}
	start, length := len(current.pieces), time.Duration(0)
	for start > 0 && (length < headStart || len(current.pieces)-start < headStartPieces) {
		start--
		length += current.pieces[start].duration
	}
	stream.waiting = current.pieces[start:]
}

func (stream *Stream) takePiece() error {
	for len(stream.waiting) == 0 {
		if err := stream.waitForMore(); err != nil {
			return err
		}
	}
	taken := stream.waiting[0]
	stream.waiting = stream.waiting[1:]
	stream.next = taken.number + 1

	content, _, err := stream.fetch(taken.address, maxPieceBytes)
	if stream.ctx.Err() != nil {
		return stream.ctx.Err()
	}
	sound, contentType := soundIn(content)
	isUsable := err == nil && contentType != "" && (stream.ContentType == "" || contentType == stream.ContentType)
	if isUsable {
		stream.ContentType, stream.sound, stream.lost = contentType, sound, 0
		return nil
	}

	// One missing piece is a short gap; several mean that something is wrong.
	stream.lost++
	if stream.lost < maxLostPieces {
		return nil
	}
	if err == nil {
		err = errUnsupported
	}
	return err
}

// waitForMore asks for the playlist again, no sooner than a new piece can be in it.
func (stream *Stream) waitForMore() error {
	if stream.hasEnd {
		return io.EOF
	}
	if time.Since(stream.newAt) > longestSilence+stream.pieceLength {
		return errStopped
	}
	wait := max(stream.pieceLength/2, shortestWait) - time.Since(stream.askedAt)
	select {
	case <-stream.ctx.Done():
		return stream.ctx.Err()
	case <-time.After(wait):
	}

	content, base, err := stream.fetch(stream.address, maxPlaylistBytes)
	stream.askedAt = time.Now()
	if err != nil {
		return stream.ctx.Err()
	}
	current, err := parsePlaylist(string(content), base)
	if err != nil {
		return err
	}
	stream.follow(current)
	return nil
}

// follow picks the pieces that are new. A station that starts over counts from the
// beginning again; a list that is only a little behind is an old copy.
func (stream *Stream) follow(current playlist) {
	count := len(current.pieces)
	if count > 0 && current.pieces[count-1].number+count < stream.next {
		stream.note(current)
		stream.join(current)
		return
	}
	for index, piece := range current.pieces {
		if piece.number >= stream.next {
			stream.note(current)
			stream.waiting = current.pieces[index:]
			return
		}
	}
	stream.hasEnd = current.hasEnded
}

func (stream *Stream) note(current playlist) {
	stream.pieceLength, stream.hasEnd = current.pieceLength, current.hasEnded
	stream.askedAt, stream.newAt = time.Now(), time.Now()
}

func (stream *Stream) fetch(address string, limit int64) ([]byte, *url.URL, error) {
	ctx, cancel := context.WithTimeout(stream.ctx, fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("User-Agent", stream.agent)
	response, err := stream.client.Do(request)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("the station answered %d", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err == nil && int64(len(content)) > limit {
		err = errUnsupported
	}
	return content, response.Request.URL, err
}
