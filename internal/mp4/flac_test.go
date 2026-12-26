package mp4

import (
	"bytes"
	"slices"
	"testing"
)

var flacInfo = bytes.Repeat([]byte{7}, streamInfoBytes)

// startWith makes the start of an MP4 file with these blocks of FLAC.
func startWith(sampleName string, blocks []byte) []byte {
	config := appendBox(nil, "dfLa", append(words(0), blocks...))
	sample := appendBox(nil, sampleName, append(make([]byte, soundSampleHeaderBytes), config...))
	tables := appendBox(nil, "stsd", append(words(0, 1), sample...))
	track := appendBox(nil, "mdia", appendBox(nil, "minf", appendBox(nil, "stbl", tables)))
	return appendBox(appendBox(nil, "ftyp", []byte("iso5")), "moov", appendBox(nil, "trak", track))
}

func TestFlacStart(t *testing.T) {
	expected := slices.Concat([]byte("fLaC"), []byte{0x80, 0, 0, streamInfoBytes}, flacInfo)
	extra := []byte{0x84, 0, 0, 1, 9}
	for name, blocks := range map[string][]byte{
		"one block":  slices.Concat([]byte{0x80, 0, 0, streamInfoBytes}, flacInfo),
		"two blocks": slices.Concat([]byte{0, 0, 0, streamInfoBytes}, flacInfo, extra),
	} {
		if start, err := FlacStart(startWith("fLaC", blocks)); err != nil || !bytes.Equal(start, expected) {
			t.Errorf("%s: got %v, %v", name, start, err)
		}
	}
}

func TestStartsWithoutOpenFlac(t *testing.T) {
	good := slices.Concat([]byte{0x80, 0, 0, streamInfoBytes}, flacInfo)
	for name, start := range map[string][]byte{
		"protected":     startWith("enca", good),
		"cut off":       startWith("fLaC", good[:20]),
		"another block": startWith("fLaC", slices.Concat([]byte{0x84, 0, 0, streamInfoBytes}, flacInfo)),
		"nothing":       nil,
	} {
		if _, err := FlacStart(start); err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}
}

func TestFragments(t *testing.T) {
	content := fragment(words(0, 1), "sound")
	found, err := ReadFragment(content[:FragmentHeaderBytes], int64(len(content)))
	if err != nil || found.SoundBytes != 5 {
		t.Fatalf("got %+v, %v", found, err)
	}
	if sound, err := found.SoundIn(content); err != nil || string(sound) != "sound" {
		t.Errorf("got %q, %v", sound, err)
	}
	// Another file than the one that was measured.
	if _, err := found.SoundIn(append(content, 1)); err == nil {
		t.Error("a longer fragment was accepted")
	}
	if _, err := ReadFragment([]byte("something else"), 1000); err == nil {
		t.Error("another file was accepted")
	}
	if _, err := ReadFragment(content[:FragmentHeaderBytes], 20); err == nil {
		t.Error("a fragment without sound was accepted")
	}
}
