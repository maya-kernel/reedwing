package audio

import (
	"context"
	"errors"
	"io"
	"os"
)

// Stream reads one song. Reading past what has arrived waits for it, so a
// player can jump ahead while the song is still loading.
type Stream struct {
	ContentType string
	// Version changes when the same song comes from a different file, so a player
	// never joins pieces of two files.
	Version string

	ctx      context.Context
	download *download
	file     *os.File
	size     int64
	offset   int64
	release  func()
}

func (stream *Stream) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}

	available, err := stream.download.waitForByte(stream.ctx, stream.offset)
	if err != nil {
		return 0, err
	}

	wanted := min(int64(len(buffer)), available-stream.offset)
	count, err := stream.file.ReadAt(buffer[:wanted], stream.offset)
	stream.offset += int64(count)
	return count, err
}

// Seek moves without waiting; the next Read waits if it has to.
func (stream *Stream) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += stream.offset
	case io.SeekEnd:
		offset += stream.size
	}
	if offset < 0 {
		return 0, errors.New("seek before the start of the song")
	}

	stream.offset = offset
	return offset, nil
}

// Close must be called once; the file can't be cleaned up before that.
func (stream *Stream) Close() error {
	defer stream.release()
	return stream.file.Close()
}
