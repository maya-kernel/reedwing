package audio

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

const (
	unknownSize     = -1
	maxSongBytes    = 300 << 20
	copyBufferBytes = 64 << 10
	signatureBytes  = 12

	mp4Type  = "audio/mp4"
	webmType = "audio/webm"
	flacType = "audio/flac"
)

var (
	errIncomplete = errors.New("the audio ended early")
	errTooLarge   = errors.New("the audio is too large")
	errNotAudio   = errors.New("the source sent something other than audio")
)

// download is one song being saved to a file, readable while it still grows.
type download struct {
	path string
	// ready closes once the size and type are known, or the download failed.
	ready chan struct{}

	mutex       sync.Mutex
	grown       chan struct{} // closed and replaced whenever the fields below change
	size        int64
	written     int64
	contentType string
	isFinished  bool
	err         error

	// cancel stops the download. It is set once, before anyone else can see the download.
	cancel context.CancelFunc

	// Guarded by the library's mutex.
	readers      int
	lastUsed     time.Time
	isPassedOver bool
}

func newDownload(path string) *download {
	return &download{
		path:  path,
		ready: make(chan struct{}),
		grown: make(chan struct{}),
		size:  unknownSize,
	}
}

// run saves the source's audio and returns why it failed, if it did.
func (download *download) run(ctx context.Context, source Source, id string, maxBytes int64) error {
	err := download.save(ctx, source, id, maxBytes)
	download.finish(err)
	return err
}

func (download *download) save(ctx context.Context, source Source, id string, maxBytes int64) error {
	body, size, err := source.OpenAudio(ctx, id)
	if err != nil {
		return err
	}
	defer body.Close()

	input := bufio.NewReaderSize(body, maxHeadBytes)
	signature, err := input.Peek(signatureBytes)
	if err != nil {
		return fmt.Errorf("read the first bytes: %w", err)
	}
	contentType, isAudio := audioType(signature)
	if !isAudio {
		return errNotAudio
	}

	file, err := os.Create(download.path)
	if err != nil {
		return err
	}
	defer file.Close()

	// Lavalink claims an absurd length when it doesn't know it.
	if size <= 0 || size > maxSongBytes {
		size = unknownSize
	}
	if size == unknownSize && contentType == mp4Type {
		size = mp4Length(input)
	}
	if size > maxBytes {
		return errTooLarge
	}
	download.start(contentType, size)

	if size == unknownSize {
		return download.copy(file, input, size)
	}
	// Lavalink also reports a broken connection after the last byte, so stop there.
	return download.copy(file, io.LimitReader(input, size), size)
}

func (download *download) copy(file *os.File, input io.Reader, size int64) error {
	buffer := make([]byte, copyBufferBytes)
	var total int64
	for {
		count, readErr := input.Read(buffer)
		if _, err := file.Write(buffer[:count]); err != nil {
			return err
		}

		total += int64(count)
		if total > maxSongBytes {
			return errTooLarge
		}
		download.grow(total)

		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return readErr
		}
	}

	if size != unknownSize && total != size {
		return errIncomplete
	}
	return nil
}

func (download *download) start(contentType string, size int64) {
	download.mutex.Lock()
	defer download.mutex.Unlock()

	download.contentType = contentType
	download.size = size
	if size != unknownSize {
		close(download.ready)
	}
}

func (download *download) grow(written int64) {
	download.mutex.Lock()
	defer download.mutex.Unlock()

	download.written = written
	download.announce()
}

func (download *download) finish(err error) {
	download.mutex.Lock()
	defer download.mutex.Unlock()

	wasReady := download.contentType != "" && download.size != unknownSize
	if download.size == unknownSize {
		download.size = download.written
	}
	download.isFinished = true
	download.err = err
	download.announce()
	if !wasReady {
		close(download.ready)
	}
}

func (download *download) announce() {
	close(download.grown)
	download.grown = make(chan struct{})
}

func (download *download) isReady() bool {
	select {
	case <-download.ready:
		return true
	default:
		return false
	}
}

// waitBriefly returns once the song can be read or has failed, or when time is up.
func (download *download) waitBriefly(ctx context.Context, limit time.Duration) {
	select {
	case <-download.ready:
	case <-time.After(limit):
	case <-ctx.Done():
	}
}

// waitForEither returns the first download that can be read. When neither can, it
// returns the second.
func waitForEither(ctx context.Context, first, second *download) *download {
	select {
	case <-first.ready:
		if first.waitUntilReady(ctx) == nil {
			return first
		}
	case <-second.ready:
		if second.waitUntilReady(ctx) != nil && first.waitUntilReady(ctx) == nil {
			return first
		}
	case <-ctx.Done():
	}
	return second
}

// waitUntilReady returns once the song can be read, or why it can't.
func (download *download) waitUntilReady(ctx context.Context) error {
	select {
	case <-download.ready:
	case <-ctx.Done():
		return ctx.Err()
	}

	download.mutex.Lock()
	defer download.mutex.Unlock()
	return download.err
}

// waitForByte returns how many bytes can be read, once there is one at offset.
func (download *download) waitForByte(ctx context.Context, offset int64) (int64, error) {
	for {
		download.mutex.Lock()
		written, isFinished, err, grown := download.written, download.isFinished, download.err, download.grown
		download.mutex.Unlock()

		if written > offset {
			return written, nil
		}
		if err != nil {
			return 0, err
		}
		if isFinished {
			return 0, io.EOF
		}

		select {
		case <-grown:
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

func audioType(signature []byte) (string, bool) {
	if bytes.HasPrefix(signature, []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return webmType, true
	}
	if bytes.Equal(signature[4:8], []byte("ftyp")) {
		return mp4Type, true
	}
	if bytes.HasPrefix(signature, []byte("fLaC")) {
		return flacType, true
	}
	return "", false
}

func (download *download) hasFinished() bool {
	download.mutex.Lock()
	defer download.mutex.Unlock()
	return download.isFinished
}

func (download *download) writtenBytes() int64 {
	download.mutex.Lock()
	defer download.mutex.Unlock()
	return download.written
}
