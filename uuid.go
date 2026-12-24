package main

import "encoding/hex"

type uuid [16]byte

// parseUUID accepts only the usual form with hyphens.
func parseUUID(text string) (id uuid, ok bool) {
	if len(text) != 36 || text[8] != '-' || text[13] != '-' || text[18] != '-' || text[23] != '-' {
		return uuid{}, false
	}
	return parseUUIDDigits(text[:8] + text[9:13] + text[14:18] + text[19:23] + text[24:])
}

// parseUUIDDigits parses the form without hyphens, which Mojang uses.
func parseUUIDDigits(digits string) (id uuid, ok bool) {
	if len(digits) != 32 {
		return uuid{}, false
	}
	_, err := hex.Decode(id[:], []byte(digits))
	return id, err == nil
}

func (id uuid) append(buffer []byte) []byte {
	buffer = append(hex.AppendEncode(buffer, id[:4]), '-')
	buffer = append(hex.AppendEncode(buffer, id[4:6]), '-')
	buffer = append(hex.AppendEncode(buffer, id[6:8]), '-')
	buffer = append(hex.AppendEncode(buffer, id[8:10]), '-')
	return hex.AppendEncode(buffer, id[10:])
}

func (id uuid) String() string {
	return string(id.append(make([]byte, 0, 36)))
}
