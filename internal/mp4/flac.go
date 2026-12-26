package mp4

import "encoding/binary"

const (
	flacMark = "fLaC"

	// What comes before the boxes inside these boxes.
	sampleListHeaderBytes  = 8
	soundSampleHeaderBytes = 28
	flacConfigHeaderBytes  = 4

	// A FLAC file begins with a block of this size that says how to read it. The block's
	// header is a zero for its kind and then the size.
	streamInfoBytes      = 34
	flacBlockHeaderBytes = 4
	lastFlacBlock        = 1 << 31
)

// FlacStart makes the start of an ordinary FLAC file from the start of an MP4 file that
// holds FLAC. The sound of the fragments follows it.
func FlacStart(start []byte) ([]byte, error) {
	samples, err := find(start, "moov", "trak", "mdia", "minf", "stbl", "stsd")
	if err != nil || len(samples) < sampleListHeaderBytes {
		return nil, errDamaged
	}
	// Protected sound has another name here, and so isn't found.
	sample, err := find(samples[sampleListHeaderBytes:], flacMark)
	if err != nil || len(sample) < soundSampleHeaderBytes {
		return nil, errDamaged
	}
	config, err := find(sample[soundSampleHeaderBytes:], "dfLa")
	if err != nil || len(config) < flacConfigHeaderBytes {
		return nil, errDamaged
	}

	blocks := config[flacConfigHeaderBytes:]
	if len(blocks) < flacBlockHeaderBytes+streamInfoBytes {
		return nil, errDamaged
	}
	if binary.BigEndian.Uint32(blocks)&^lastFlacBlock != streamInfoBytes {
		return nil, errDamaged
	}
	// Other blocks only hold extras, so this one is always the last.
	header := binary.BigEndian.AppendUint32([]byte(flacMark), lastFlacBlock|streamInfoBytes)
	return append(header, blocks[flacBlockHeaderBytes:][:streamInfoBytes]...), nil
}

// Fragment says where the sound is in one fragment of a file.
type Fragment struct {
	// SoundStart is how many bytes come before the sound.
	SoundStart int64
	SoundBytes int64
}

// FragmentHeaderBytes is how much of a fragment ReadFragment needs.
const FragmentHeaderBytes = headerBytes

// ReadFragment works that out from a fragment's first bytes and its size: it is a box about
// the sound, and then one with the sound.
func ReadFragment(header []byte, size int64) (Fragment, error) {
	if len(header) < headerBytes || string(header[4:headerBytes]) != "moof" {
		return Fragment{}, errDamaged
	}
	start := int64(binary.BigEndian.Uint32(header)) + headerBytes
	if start <= 2*headerBytes || start >= size {
		return Fragment{}, errDamaged
	}
	return Fragment{SoundStart: start, SoundBytes: size - start}, nil
}

// SoundIn returns the sound of a whole fragment, if it is what ReadFragment said.
func (fragment Fragment) SoundIn(content []byte) ([]byte, error) {
	if int64(len(content)) != fragment.SoundStart+fragment.SoundBytes {
		return nil, errDamaged
	}
	boxes, err := readBoxes(content)
	if err != nil {
		return nil, err
	}
	if len(boxes) != 2 || boxes[1].name != "mdat" || int64(len(boxes[1].content)) != fragment.SoundBytes {
		return nil, errDamaged
	}
	return boxes[1].content, nil
}
