package hls

import "bytes"

const (
	aacType = "audio/aac"
	mp3Type = "audio/mpeg"

	packetBytes  = 188
	packetStart  = 0x47
	noTable      = -1
	tagHeadBytes = 10
)

// What a transport stream calls its kinds of sound.
var soundTypes = map[byte]string{0x03: mp3Type, 0x04: mp3Type, 0x0f: aacType}

// soundIn takes the sound out of a piece: the piece is either nothing else, or a transport
// stream with maybe pictures and texts too. The type is empty when there is none.
func soundIn(content []byte) (sound []byte, contentType string) {
	if len(content) > packetBytes && content[0] == packetStart && content[packetBytes] == packetStart {
		return soundInPackets(content)
	}
	content = withoutTags(content)
	return content, bareType(content)
}

// withoutTags drops the ID3 tags in front, which hold the time and sometimes a title.
func withoutTags(content []byte) []byte {
	for len(content) > tagHeadBytes && bytes.HasPrefix(content, []byte("ID3")) {
		size := tagHeadBytes
		for index, part := range content[6:tagHeadBytes] {
			size += int(part&0x7f) << (7 * (3 - index))
		}
		content = content[min(size, len(content)):]
	}
	return content
}

func bareType(content []byte) string {
	if len(content) < 2 || content[0] != 0xff {
		return ""
	}
	if content[1]&0xf6 == 0xf0 {
		return aacType
	}
	if content[1]&0xe0 == 0xe0 {
		return mp3Type
	}
	return ""
}

func soundInPackets(content []byte) (sound []byte, contentType string) {
	tableID, soundID := noTable, noTable
	for len(content) >= packetBytes && content[0] == packetStart {
		packet := content[:packetBytes]
		content = content[packetBytes:]

		id := int(packet[1]&0x1f)<<8 | int(packet[2])
		isFirst := packet[1]&0x40 != 0
		payload := payloadOf(packet)
		switch {
		case id == 0 && isFirst && tableID == noTable:
			tableID = tableIn(payload)
		case id == tableID && isFirst && soundID == noTable:
			soundID, contentType = soundStreamIn(payload)
		case id == soundID && isFirst:
			sound = append(sound, withoutHead(payload)...)
		case id == soundID:
			sound = append(sound, payload...)
		}
	}
	if len(sound) == 0 {
		return nil, ""
	}
	return sound, contentType
}

func payloadOf(packet []byte) []byte {
	const hasExtra, hasPayload = 0x20, 0x10
	if packet[3]&hasPayload == 0 {
		return nil
	}
	start := 4
	if packet[3]&hasExtra != 0 {
		start += 1 + int(packet[4])
	}
	return packet[min(start, len(packet)):]
}

// tableIn finds the packets that say what the stream holds.
func tableIn(payload []byte) int {
	section := sectionIn(payload)
	const firstEntry, entryBytes = 8, 4
	for at := firstEntry; at+entryBytes <= len(section); at += entryBytes {
		if program := int(section[at])<<8 | int(section[at+1]); program != 0 {
			return int(section[at+2]&0x1f)<<8 | int(section[at+3])
		}
	}
	return noTable
}

func soundStreamIn(payload []byte) (id int, contentType string) {
	section := sectionIn(payload)
	const headBytes, entryBytes = 12, 5
	if len(section) < headBytes {
		return noTable, ""
	}
	at := headBytes + (int(section[10]&0x0f)<<8 | int(section[11]))
	for at+entryBytes <= len(section) {
		if name := soundTypes[section[at]]; name != "" {
			return int(section[at+1]&0x1f)<<8 | int(section[at+2]), name
		}
		at += entryBytes + (int(section[at+3]&0x0f)<<8 | int(section[at+4]))
	}
	return noTable, ""
}

// sectionIn returns a table without the checksum at its end.
func sectionIn(payload []byte) []byte {
	const headBytes, checksumBytes = 3, 4
	if len(payload) == 0 {
		return nil
	}
	start := 1 + int(payload[0])
	if start+headBytes > len(payload) {
		return nil
	}
	section := payload[start:]
	end := headBytes + (int(section[1]&0x0f)<<8 | int(section[2])) - checksumBytes
	return section[:max(0, min(end, len(section)))]
}

// withoutHead drops what stands in front of the sound: when to play it.
func withoutHead(payload []byte) []byte {
	const fixedBytes = 9
	if len(payload) < fixedBytes || !bytes.HasPrefix(payload, []byte{0, 0, 1}) {
		return nil
	}
	return payload[min(fixedBytes+int(payload[8]), len(payload)):]
}
