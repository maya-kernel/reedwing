package audio

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"slices"
	"testing"
)

func box(name string, contentBytes int) []byte {
	header := binary.BigEndian.AppendUint32(nil, uint32(boxHeaderBytes+contentBytes))
	return append(append(header, name...), make([]byte, contentBytes)...)
}

func longBox(name string, contentBytes int) []byte {
	header := append(binary.BigEndian.AppendUint32(nil, 1), name...)
	header = binary.BigEndian.AppendUint64(header, uint64(longBoxHeaderBytes+contentBytes))
	return append(header, make([]byte, contentBytes)...)
}

func TestMP4Length(t *testing.T) {
	start := append(box("ftyp", 16), box("moov", 90_000)...)
	cases := map[string]struct {
		file []byte
		want int64
	}{
		"audio last":     {slices.Concat(start, box("mdat", 500_000)), int64(len(start)) + 500_008},
		"long audio box": {slices.Concat(start, longBox("mdat", 500_000)), int64(len(start)) + 500_016},
		"no audio box":   {start, unknownSize},
		"size missing":   {slices.Concat(start, []byte("\x00\x00\x00\x00mdat12345678")), unknownSize},
		"nonsense":       {bytes.Repeat([]byte("<html>"), 100), unknownSize},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			input := bufio.NewReaderSize(bytes.NewReader(test.file), maxHeadBytes)
			if got := mp4Length(input); got != test.want {
				t.Fatalf("got %d, want %d", got, test.want)
			}
			if rest, err := io.ReadAll(input); err != nil || !bytes.Equal(rest, test.file) {
				t.Fatal("used up part of the file")
			}
		})
	}
}

// Lavalink claims the largest possible length and ends with a broken connection.
func TestWrongLengthFromTheSource(t *testing.T) {
	whole := append(box("ftyp", 16), box("mdat", 200_000)...)

	t.Run("whole song", func(t *testing.T) {
		source := &fakeSource{content: whole, size: math.MaxInt64, endErr: io.ErrUnexpectedEOF}
		stream := play(t, openLibrary(t, source, &fakeSource{}, 1<<30), video)
		defer stream.Close()
		if read, err := io.ReadAll(stream); err != nil || !bytes.Equal(read, whole) {
			t.Fatalf("read %d bytes, error %v", len(read), err)
		}
	})
	t.Run("cut short", func(t *testing.T) {
		source := &fakeSource{content: whole[:100_000], size: math.MaxInt64, endErr: io.ErrUnexpectedEOF}
		stream := play(t, openLibrary(t, source, &fakeSource{}, 1<<30), video)
		defer stream.Close()
		if _, err := io.ReadAll(stream); err == nil {
			t.Fatal("a cut-off song looked whole")
		}
	})
}
