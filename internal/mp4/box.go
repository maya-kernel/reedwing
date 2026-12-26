package mp4

import (
	"encoding/binary"
	"errors"
)

const headerBytes = 8

var errDamaged = errors.New("the MP4 file is damaged")

// box is one part of an MP4 file: a size, a name of four letters and the content, which
// is often more boxes.
type box struct {
	name    string
	content []byte
}

// readBoxes splits a file, or the content of a box, into the boxes in it.
func readBoxes(content []byte) ([]box, error) {
	var boxes []box
	for len(content) > 0 {
		if len(content) < headerBytes {
			return nil, errDamaged
		}
		size, header := uint64(binary.BigEndian.Uint32(content)), uint64(headerBytes)
		// 1 means the real size didn't fit and follows the name.
		if size == 1 {
			if header = 2 * headerBytes; uint64(len(content)) < header {
				return nil, errDamaged
			}
			size = binary.BigEndian.Uint64(content[headerBytes:])
		}
		if size < header || size > uint64(len(content)) {
			return nil, errDamaged
		}
		boxes = append(boxes, box{string(content[4:headerBytes]), content[header:size]})
		content = content[size:]
	}
	return boxes, nil
}

// find follows names down into a box.
func find(content []byte, names ...string) ([]byte, error) {
	for _, name := range names {
		boxes, err := readBoxes(content)
		if err != nil {
			return nil, err
		}
		content = nil
		for _, box := range boxes {
			if box.name == name {
				content = box.content
				break
			}
		}
		if content == nil {
			return nil, errDamaged
		}
	}
	return content, nil
}

func appendBox(target []byte, name string, contents ...[]byte) []byte {
	size := headerBytes
	for _, content := range contents {
		size += len(content)
	}
	target = binary.BigEndian.AppendUint32(target, uint32(size))
	target = append(target, name...)
	for _, content := range contents {
		target = append(target, content...)
	}
	return target
}

// numbers reads a box's content from the start. Reading past the end gives zeros and
// is remembered.
type numbers struct {
	content  []byte
	hasEnded bool
}

func (numbers *numbers) next() uint32 {
	if len(numbers.content) < 4 {
		numbers.hasEnded = true
		return 0
	}
	value := binary.BigEndian.Uint32(numbers.content)
	numbers.content = numbers.content[4:]
	return value
}
