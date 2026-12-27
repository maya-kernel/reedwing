package hls

import (
	"bytes"
	"testing"
)

const (
	testTableID = 0x100
	testVideoID = 0x101
	testSoundID = 0x102
)

// packet fills what is left with an extra field, as senders do.
func packet(id int, isFirst bool, payload []byte) []byte {
	head := []byte{packetStart, byte(id >> 8), byte(id), 0x10}
	if isFirst {
		head[1] |= 0x40
	}
	if spare := packetBytes - len(head) - len(payload); spare > 0 {
		head[3] = 0x30
		extra := append([]byte{byte(spare - 1)}, bytes.Repeat([]byte{0xff}, spare-1)...)
		head = append(head, extra...)
	}
	return append(head, payload...)
}

func section(body ...byte) []byte {
	const checksumBytes = 4
	length := len(body) + checksumBytes
	return append([]byte{0, 0, 0xb0 | byte(length>>8), byte(length)}, append(body, 0, 0, 0, 0)...)
}

func timed(sound string) []byte {
	return append([]byte{0, 0, 1, 0xc0, 0, 0, 0x80, 0x80, 5, 1, 2, 3, 4, 5}, sound...)
}

func TestSoundIsTakenOutOfPackets(t *testing.T) {
	content := bytes.Join([][]byte{
		packet(0, true, section(0, 1, 0xc1, 0, 0, 0, 1, 0xe0|testTableID>>8, testTableID&0xff)),
		packet(testTableID, true, section(
			0, 1, 0xc1, 0, 0, 0xe1, 2, 0xf0, 0,
			0x1b, 0xe0|testVideoID>>8, testVideoID&0xff, 0xf0, 2, 9, 9,
			0x0f, 0xe0|testSoundID>>8, testSoundID&0xff, 0xf0, 0,
		)),
		packet(testVideoID, true, timed("picture")),
		packet(testSoundID, true, timed("one ")),
		packet(testVideoID, false, []byte("picture")),
		packet(testSoundID, false, []byte("two ")),
		packet(testSoundID, true, timed("three")),
	}, nil)

	sound, contentType := soundIn(content)
	if string(sound) != "one two three" || contentType != aacType {
		t.Errorf("got %q as %q", sound, contentType)
	}
}

func FuzzSoundInAnything(f *testing.F) {
	f.Add(append(packet(0, true, []byte{250, 1}), packet(0, true, []byte{0, 0, 0xff, 0xff})...))
	f.Add([]byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7f"))
	f.Fuzz(func(t *testing.T, content []byte) {
		if sound, _ := soundIn(content); len(sound) > len(content) {
			t.Error("more came out than went in")
		}
	})
}
