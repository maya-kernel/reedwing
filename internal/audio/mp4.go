package audio

import (
	"bufio"
	"encoding/binary"
	"math"
)

const (
	boxHeaderBytes     = 8
	longBoxHeaderBytes = 16

	indexHeaderBytes     = 24
	longIndexHeaderBytes = 32
	indexEntryBytes      = 12

	// Everything before a song's audio fits in this; for minutes it is about 100 KB.
	maxHeadBytes = 4 << 20
)

// mp4Length works out a whole file's length from its start. An MP4 file is a row
// of boxes that each begin with their size, and the last one, mdat, holds the
// audio. A file cut into fragments has many of those, and an index, sidx, that lists
// how long each fragment is. It reads ahead without using anything up. The answer is
// unknownSize when the file is laid out differently.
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

		switch name {
		case "mdat":
			return offset
		case "moof":
			return unknownSize
		case "sidx":
			return fragmentsEnd(input, offset-size, offset)
		}
	}
	return unknownSize
}

// fragmentsEnd returns where the last fragment ends, from the index between start
// and end.
func fragmentsEnd(input *bufio.Reader, start, end int64) int64 {
	if end > maxHeadBytes {
		return unknownSize
	}
	head, err := input.Peek(int(end))
	if err != nil {
		return unknownSize
	}

	index := head[start+boxHeaderBytes:]
	if len(index) < indexHeaderBytes {
		return unknownSize
	}
	// Version 1 has two longer fields.
	firstFragment, header := int64(binary.BigEndian.Uint32(index[16:])), indexHeaderBytes
	if index[0] == 1 {
		header = longIndexHeaderBytes
		if len(index) < header {
			return unknownSize
		}
		firstFragment = int64(binary.BigEndian.Uint64(index[20:]))
	}

	count := int(binary.BigEndian.Uint16(index[header-2:]))
	fragments := index[header:]
	if count == 0 || len(fragments) < count*indexEntryBytes || firstFragment < 0 || firstFragment > maxSongBytes {
		return unknownSize
	}
	total := end + firstFragment
	for entry := range count {
		// The first bit says what the entry points at, the rest is its size.
		size := binary.BigEndian.Uint32(fragments[entry*indexEntryBytes:])
		total += int64(size & math.MaxInt32)
	}
	return total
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
