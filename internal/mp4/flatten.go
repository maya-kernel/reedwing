// Package mp4 turns songs that arrive in fragments into ordinary MP4 files. Some
// players, Windows' own among them, can't play fragments.
package mp4

import (
	"encoding/binary"
	"slices"
)

// Flags that say which numbers a box holds.
const (
	hasBaseOffset        = 0x1
	hasDescription       = 0x2
	hasDefaultDuration   = 0x8
	hasDefaultSize       = 0x10
	hasDataOffset        = 0x1
	hasFirstFlags        = 0x4
	hasDurations         = 0x100
	hasSizes             = 0x200
	hasFlags             = 0x400
	hasCompositionOffset = 0x800

	flagBits = 0xFFFFFF
)

// fileType says that this is an ordinary file with sound.
var fileType = []byte("M4A \x00\x00\x00\x00M4A mp42isom")

// song is what the fragments hold together. A sample is a few hundredths of a second.
type song struct {
	sizes     []uint32
	durations []uint32
	// chunks are how many samples each fragment had.
	chunks []uint32
	audio  []byte
	// maxSamples stops a damaged file from claiming billions.
	maxSamples int
}

// Flatten returns the same song as one piece.
func Flatten(fragmented []byte) ([]byte, error) {
	boxes, err := readBoxes(fragmented)
	if err != nil {
		return nil, err
	}

	var header []byte
	whole := song{maxSamples: len(fragmented)}
	for _, box := range boxes {
		switch box.name {
		case "moov":
			header = box.content
		case "moof":
			err = whole.addFragment(box.content, header)
		case "mdat":
			whole.audio = append(whole.audio, box.content...)
		}
		if err != nil {
			return nil, err
		}
	}
	if header == nil || len(whole.sizes) == 0 || sum(whole.sizes) != uint64(len(whole.audio)) {
		return nil, errDamaged
	}
	return whole.file(header)
}

// addFragment notes the samples a fragment describes. Their audio follows it.
func (song *song) addFragment(fragment, header []byte) error {
	defaults, err := find(header, "mvex", "trex")
	if err != nil {
		return err
	}
	usual := numbers{content: defaults}
	for range 3 {
		usual.next()
	}
	duration, size := usual.next(), usual.next()

	track, err := find(fragment, "traf")
	if err != nil {
		return err
	}
	settings, err := find(track, "tfhd")
	if err != nil {
		return err
	}
	fields := numbers{content: settings}
	flags := fields.next() & flagBits
	fields.next()
	if flags&hasBaseOffset != 0 {
		fields.next()
		fields.next()
	}
	if flags&hasDescription != 0 {
		fields.next()
	}
	if flags&hasDefaultDuration != 0 {
		duration = fields.next()
	}
	if flags&hasDefaultSize != 0 {
		size = fields.next()
	}

	boxes, err := readBoxes(track)
	if err != nil {
		return err
	}
	before := len(song.sizes)
	for _, box := range boxes {
		if box.name == "trun" {
			if err := song.addSamples(box.content, duration, size); err != nil {
				return err
			}
		}
	}
	song.chunks = append(song.chunks, uint32(len(song.sizes)-before))
	return nil
}

func (song *song) addSamples(run []byte, usualDuration, usualSize uint32) error {
	fields := numbers{content: run}
	flags, count := fields.next()&flagBits, fields.next()
	if uint64(len(song.sizes))+uint64(count) > uint64(song.maxSamples) {
		return errDamaged
	}
	if flags&hasDataOffset != 0 {
		fields.next()
	}
	if flags&hasFirstFlags != 0 {
		fields.next()
	}

	for range count {
		duration, size := usualDuration, usualSize
		if flags&hasDurations != 0 {
			duration = fields.next()
		}
		if flags&hasSizes != 0 {
			size = fields.next()
		}
		if flags&hasFlags != 0 {
			fields.next()
		}
		if flags&hasCompositionOffset != 0 {
			fields.next()
		}
		if fields.hasEnded || size == 0 {
			return errDamaged
		}
		song.durations = append(song.durations, duration)
		song.sizes = append(song.sizes, size)
	}
	return nil
}

// file puts the header in front, so a player can start and jump before it has it all.
func (song *song) file(header []byte) ([]byte, error) {
	result := appendBox(nil, "ftyp", fileType)

	// The header says where the audio starts, which depends on how long the header is.
	draft, err := song.header(header, 0)
	if err != nil {
		return nil, err
	}
	start := len(result) + len(draft) + headerBytes
	final, err := song.header(header, uint32(start))
	if err != nil {
		return nil, err
	}
	return appendBox(append(result, final...), "mdat", song.audio), nil
}

func (song *song) header(old []byte, audioStart uint32) ([]byte, error) {
	overall, err := find(old, "mvhd")
	if err != nil {
		return nil, err
	}
	media, err := find(old, "trak", "mdia", "mdhd")
	if err != nil {
		return nil, err
	}
	overallScale, mediaScale := timescale(overall), timescale(media)
	if overallScale == 0 || mediaScale == 0 {
		return nil, errDamaged
	}

	length := sum(song.durations)
	overallLength := length * uint64(overallScale) / uint64(mediaScale)
	return rebuilt("moov", old, func(name string, content []byte) ([]byte, bool) {
		switch name {
		case "mvhd":
			return withLength(content, 16, overallLength), true
		case "tkhd":
			return withLength(content, 20, overallLength), true
		case "mdhd":
			return withLength(content, 16, length), true
		// What the fragments needed, and an edit list made for them.
		case "mvex", "edts":
			return nil, false
		case "stts":
			return song.durationTable(), true
		case "stsc":
			return song.chunkTable(), true
		case "stsz":
			return song.sizeTable(), true
		case "stco":
			return song.positionTable(audioStart), true
		}
		return content, true
	})
}

// rebuilt copies a box and lets change replace or drop the boxes in it.
func rebuilt(name string, content []byte, change func(name string, content []byte) ([]byte, bool)) ([]byte, error) {
	boxes, err := readBoxes(content)
	if err != nil {
		return nil, err
	}
	var inside []byte
	for _, box := range boxes {
		if slices.Contains([]string{"trak", "mdia", "minf", "stbl"}, box.name) {
			copied, err := rebuilt(box.name, box.content, change)
			if err != nil {
				return nil, err
			}
			inside = append(inside, copied...)
			continue
		}
		if changed, isKept := change(box.name, box.content); isKept {
			inside = appendBox(inside, box.name, changed)
		}
	}
	return appendBox(nil, name, inside), nil
}

// timescale returns how many units a second has. Version 1 has longer times before it.
func timescale(header []byte) uint32 {
	position := 12
	if len(header) > 0 && header[0] == 1 {
		position = 20
	}
	if len(header) < position+4 {
		return 0
	}
	return binary.BigEndian.Uint32(header[position:])
}

// withLength writes a length at its place, which is 8 bytes later in version 1.
func withLength(header []byte, position int, length uint64) []byte {
	changed := slices.Clone(header)
	if len(changed) > 0 && changed[0] == 1 {
		if position += 8; len(changed) >= position+8 {
			binary.BigEndian.PutUint64(changed[position:], length)
		}
		return changed
	}
	if len(changed) >= position+4 {
		binary.BigEndian.PutUint32(changed[position:], uint32(length))
	}
	return changed
}

func sum(values []uint32) uint64 {
	var total uint64
	for _, value := range values {
		total += uint64(value)
	}
	return total
}
