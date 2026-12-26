package mp4

import "encoding/binary"

// Every table starts with its version and flags, both 0 here, and a count.

func table(count int, values []uint32) []byte {
	content := make([]byte, 4, 4*(len(values)+2))
	content = binary.BigEndian.AppendUint32(content, uint32(count))
	for _, value := range values {
		content = binary.BigEndian.AppendUint32(content, value)
	}
	return content
}

// durationTable says how long samples are: how many in a row, then their duration.
func (song *song) durationTable() []byte {
	var values []uint32
	for position, duration := range song.durations {
		if position > 0 && duration == song.durations[position-1] {
			values[len(values)-2]++
			continue
		}
		values = append(values, 1, duration)
	}
	return table(len(values)/2, values)
}

// chunkTable says how many samples chunks have: from which chunk on, how many, and that
// they all use the first description.
func (song *song) chunkTable() []byte {
	var values []uint32
	for position, count := range song.chunks {
		if position > 0 && count == song.chunks[position-1] {
			continue
		}
		values = append(values, uint32(position+1), count, 1)
	}
	return table(len(values)/3, values)
}

// sizeTable starts with a size for all samples, which is 0 as they differ.
func (song *song) sizeTable() []byte {
	content := make([]byte, 8, 4*(len(song.sizes)+3))
	return append(content, table(len(song.sizes), song.sizes)[4:]...)
}

// positionTable says where in the file each chunk starts.
func (song *song) positionTable(audioStart uint32) []byte {
	positions := make([]uint32, 0, len(song.chunks))
	sizes := song.sizes
	for _, count := range song.chunks {
		positions = append(positions, audioStart)
		audioStart += uint32(sum(sizes[:count]))
		sizes = sizes[count:]
	}
	return table(len(positions), positions)
}
