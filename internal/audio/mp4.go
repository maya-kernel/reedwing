package audio

import (
	"bufio"
	"encoding/binary"
)

const (
	boxHeaderBytes     = 8
	longBoxHeaderBytes = 16
	// Everything before a song's audio fits in this; for minutes it is about 100 KB.
	maxHeadBytes = 4 << 20
)

// mp4Length works out a whole file's length from its start. An MP4 file is a row
// of boxes that each begin with their size, and the last one, mdat, holds the
// audio. It reads ahead without using anything up. The answer is unknownSize when
// the file is laid out differently.
func mp4Length(input *bufio.Reader) int64 {
	var offset int64
	for offset+longBoxHeaderBytes <= maxHeadBytes {
		head, err := input.Peek(int(offset + longBoxHeaderBytes))
		if err != nil {
			return unknownSize
		}

		size, isValid := boxSize(head[offset:])
		if !isValid {
			return unknownSize
		}
		name := string(head[offset+4 : offset+boxHeaderBytes])
		offset += size
		if name == "mdat" {
			return offset
		}
	}
	return unknownSize
}

func boxSize(header []byte) (int64, bool) {
	size := int64(binary.BigEndian.Uint32(header))
	smallest := int64(boxHeaderBytes)
	// 1 means the real size didn't fit and follows the name.
	if size == 1 {
		size = int64(binary.BigEndian.Uint64(header[boxHeaderBytes:]))
		smallest = longBoxHeaderBytes
	}
	return size, size >= smallest && size <= maxSongBytes
}
