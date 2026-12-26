package ytdlp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How long the size may come after the first audio. Both are sent together.
const sizeWait = time.Second

// audioOutput reads what yt-dlp prints. Its end counts as success only when the
// program says so too: a failed run also just stops printing.
type audioOutput struct {
	*bufio.Reader
	pipe    io.ReadCloser
	command *exec.Cmd
	remarks *remarks
	exited  bool
}

// startOutput runs a command that prints the size on its first line of remarks, and the
// audio as its output.
func startOutput(ctx context.Context, command *exec.Cmd) (*audioOutput, int64, error) {
	remarks := newRemarks()
	command.Stderr = remarks
	pipe, err := command.StdoutPipe()
	if err != nil {
		return nil, 0, err
	}
	if err := command.Start(); err != nil {
		return nil, 0, fmt.Errorf("start yt-dlp: %w", err)
	}

	output := &audioOutput{pipe: pipe, command: command, remarks: remarks}
	output.Reader = bufio.NewReader(readerFunc(output.read))
	if _, err := output.Peek(1); err != nil {
		output.Close()
		return nil, 0, err
	}
	return output, remarks.size(ctx), nil
}

func (output *audioOutput) read(buffer []byte) (int, error) {
	count, err := output.pipe.Read(buffer)
	if !errors.Is(err, io.EOF) || output.exited {
		return count, err
	}

	output.exited = true
	if exitErr := output.command.Wait(); exitErr != nil {
		return count, fmt.Errorf("yt-dlp: %w: %s", exitErr, output.remarks.last())
	}
	return count, io.EOF
}

func (output *audioOutput) Close() error {
	if output.exited {
		return nil
	}

	output.exited = true
	output.pipe.Close()
	// Stopped early on purpose, so how it exits doesn't matter.
	_ = output.command.Process.Kill()
	_ = output.command.Wait()
	return nil
}

type readerFunc func(buffer []byte) (int, error)

func (read readerFunc) Read(buffer []byte) (int, error) { return read(buffer) }

// remarks collects what yt-dlp says besides the audio.
type remarks struct {
	mutex sync.Mutex
	text  bytes.Buffer
	// hasLine closes once the first line is whole.
	hasLine chan struct{}
	isWhole bool
}

func newRemarks() *remarks {
	return &remarks{hasLine: make(chan struct{})}
}

func (remarks *remarks) Write(piece []byte) (int, error) {
	remarks.mutex.Lock()
	defer remarks.mutex.Unlock()

	if !remarks.isWhole && bytes.ContainsRune(piece, '\n') {
		remarks.isWhole = true
		defer close(remarks.hasLine)
	}
	return remarks.text.Write(piece)
}

// size reads the first line, which is a number, or "NA" when yt-dlp doesn't know it.
func (remarks *remarks) size(ctx context.Context) int64 {
	select {
	case <-remarks.hasLine:
	case <-time.After(sizeWait):
	case <-ctx.Done():
	}

	remarks.mutex.Lock()
	defer remarks.mutex.Unlock()
	line, _, _ := strings.Cut(remarks.text.String(), "\n")
	size, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	if err != nil || size <= 0 {
		return unknownSize
	}
	return size
}

func (remarks *remarks) last() string {
	remarks.mutex.Lock()
	defer remarks.mutex.Unlock()
	return lastLine(remarks.text.String())
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return lines[len(lines)-1]
}
