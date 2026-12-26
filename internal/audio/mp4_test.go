package audio

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"slices"
	"testing"

	"github.com/maya-kernel/reedwing/internal/song"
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

// indexBox lists fragments that begin gap bytes after it.
func indexBox(version byte, gap uint32, sizes ...uint32) []byte {
	content := make([]byte, 12, 64) // version, flags, reference, timescale
	content[0] = version
	if version == 1 {
		content = append(content, make([]byte, 8)...)
		content = binary.BigEndian.AppendUint64(content, uint64(gap))
	} else {
		content = append(content, make([]byte, 4)...)
		content = binary.BigEndian.AppendUint32(content, gap)
	}
	content = binary.BigEndian.AppendUint32(content, uint32(len(sizes)))
	for _, size := range sizes {
		content = append(binary.BigEndian.AppendUint32(content, size), make([]byte, 8)...)
	}
	return append(box("sidx", len(content))[:boxHeaderBytes], content...)
}

func TestMP4Length(t *testing.T) {
	start := append(box("ftyp", 16), box("moov", 90_000)...)
	fragment := append(box("moof", 100), box("mdat", 50_000)...)
	size := uint32(len(fragment))
	short := slices.Concat(start, indexBox(0, 0, size, size), fragment, fragment)
	long := slices.Concat(start, indexBox(1, 16, size, size), box("free", 8), fragment, fragment)
	cases := map[string]struct {
		file []byte
		want int64
	}{
		"audio last":     {slices.Concat(start, box("mdat", 500_000)), int64(len(start)) + 500_008},
		"long audio box": {slices.Concat(start, longBox("mdat", 500_000)), int64(len(start)) + 500_016},
		"fragments":      {short, int64(len(short))},
		"long index":     {long, int64(len(long))},
		"cut index":      {short[:len(start)+20], unknownSize},
		"no index":       {slices.Concat(start, fragment, fragment), unknownSize},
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
		stream, err := openLibrary(t, source, &fakeSource{}, 1<<30).Play(t.Context(), onYouTube(video), song.BestSound)
		if err != nil {
			return // The end was noticed before anything was read.
		}
		defer stream.Close()
		if _, err := io.ReadAll(stream); err == nil {
			t.Fatal("a cut-off song looked whole")
		}
	})
}
