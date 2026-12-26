package mp4

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func words(values ...uint32) []byte {
	var content []byte
	for _, value := range values {
		content = binary.BigEndian.AppendUint32(content, value)
	}
	return content
}

// fragmentedSong is laid out like a real one: 1000 units a second, 100 a sample.
func fragmentedSong() []byte {
	tables := appendBox(nil, "stsd", words(0, 1, 42))
	for _, name := range []string{"stts", "stsc", "stco"} {
		tables = appendBox(tables, name, words(0, 0))
	}
	tables = appendBox(tables, "stsz", words(0, 0, 0))

	media := appendBox(nil, "mdhd", words(0, 0, 0, 1000, 0, 0))
	media = appendBox(media, "minf", appendBox(nil, "stbl", tables))
	track := appendBox(nil, "tkhd", make([]byte, 84))
	track = appendBox(track, "edts", words(1, 2))
	track = appendBox(track, "mdia", media)

	header := appendBox(nil, "mvhd", append(words(0, 0, 0, 500, 0), make([]byte, 80)...))
	header = appendBox(header, "trak", track)
	header = appendBox(header, "mvex", appendBox(nil, "trex", words(0, 1, 1, 100, 3, 0)))

	file := appendBox(nil, "ftyp", []byte("iso5\x00\x00\x00\x00"))
	file = appendBox(file, "moov", header)
	file = append(file, fragment(words(hasDataOffset|hasSizes, 2, 0, 4, 5), "aaaabbbbb")...)
	file = append(file, fragment(words(hasDataOffset|hasSizes, 2, 0, 1, 2), "cdd")...)
	return append(file, fragment(words(0, 1), "eee")...)
}

func fragment(run []byte, audio string) []byte {
	track := appendBox(nil, "tfhd", words(0, 1))
	track = appendBox(track, "trun", run)
	content := appendBox(nil, "moof", appendBox(nil, "traf", track))
	return appendBox(content, "mdat", []byte(audio))
}

func TestFlatten(t *testing.T) {
	file, err := Flatten(fragmentedSong())
	if err != nil {
		t.Fatal(err)
	}
	header, err := find(file, "moov")
	if err != nil {
		t.Fatal(err)
	}
	if boxes, _ := readBoxes(file); len(boxes) != 3 || string(boxes[2].content) != "aaaabbbbbcddeee" {
		t.Fatalf("got %d boxes", len(boxes))
	}

	tables := []string{"trak", "mdia", "minf", "stbl"}
	audioStart := uint32(bytes.Index(file, []byte("aaaa")))
	for name, want := range map[string][]byte{
		"stsd": words(0, 1, 42),
		"stts": words(0, 1, 5, 100),
		"stsc": words(0, 2, 1, 2, 1, 3, 1, 1),
		"stsz": words(0, 0, 5, 4, 5, 1, 2, 3),
		"stco": words(0, 3, audioStart, audioStart+9, audioStart+12),
	} {
		if got, err := find(header, append(tables, name)...); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: got %v, not %v, %v", name, got, want, err)
		}
	}

	overall, _ := find(header, "mvhd")
	media, _ := find(header, "trak", "mdia", "mdhd")
	if length := binary.BigEndian.Uint32(overall[16:]); length != 250 {
		t.Errorf("the whole file is %d units long", length)
	}
	if length := binary.BigEndian.Uint32(media[16:]); length != 500 {
		t.Errorf("the track is %d units long", length)
	}
	if _, err := find(header, "mvex"); err == nil {
		t.Error("it still says that fragments follow")
	}
}

func TestDamagedFilesAreRefused(t *testing.T) {
	whole := fragmentedSong()
	for length := range len(whole) {
		// A cut right after a fragment leaves a shorter song.
		if file, err := Flatten(whole[:length]); err == nil && !bytes.Contains(whole[length:], []byte("moof")) {
			t.Fatalf("%d of %d bytes became a file of %d", length, len(whole), len(file))
		}
	}
	for position := range whole {
		damaged := bytes.Clone(whole)
		damaged[position] ^= 0xFF
		_, _ = Flatten(damaged)
	}
}
