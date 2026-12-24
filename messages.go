package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Reads and writes the JSON messages, see PROTOCOL.md.

const (
	protocolVersion = 1
	unknownEntityID = -1

	maxNameLength = 16
	// Longest namespace and path of an entity type
	maxTypePartLength = 64
	// The mod version is only shown in the log
	maxModLength = 32
)

// WebSocket close codes. The mod doesn't reconnect by itself after the codes 4000 - 4099.
const (
	// The client doesn't follow the protocol or uses another protocol version.
	closeProtocolError = 4000
	closeWrongPassword = 4001
	// Mojang didn't confirm that the player owns the account.
	closeNotVerified = 4002
	// The same player connected from somewhere else.
	closeReplaced = 4003
	closeKicked   = 4004

	closeGatewayFull       = 4100
	closeLoginTimeout      = 4101
	closeMojangUnavailable = 4102
	closeTooManyMessages   = 4103
)

// message has the fields of all messages from clients.
type message struct {
	Type string `json:"type"`

	// login
	Protocol number `json:"protocol"`
	Mod      string `json:"mod"`
	Name     string `json:"name"`
	UUID     string `json:"uuid"`
	Nonce    string `json:"nonce"`
	Proof    string `json:"proof"`

	// pat
	Entity struct {
		UUID string `json:"uuid"`
		ID   number `json:"id"`
		Type string `json:"type"`
	} `json:"entity"`
	SelfID number `json:"selfId"`
}

// number is a 32-bit integer which remembers whether it was in the message.
type number struct {
	value   int32
	present bool
}

func (n *number) UnmarshalJSON(content []byte) error {
	value, err := strconv.ParseInt(string(content), 10, 32)
	if err != nil {
		return &json.UnmarshalTypeError{Value: string(content)}
	}
	*n = number{int32(value), true}
	return nil
}

type login struct {
	player profile
	mod    string
	nonce  string
	proof  string
}

type pat struct {
	entity     uuid
	entityID   int32
	entityType string
	selfID     int32
}

// parseMessage returns a typeError separately, because it doesn't matter for messages which we don't know.
func parseMessage(content []byte) (parsed message, typeError, err error) {
	err = json.Unmarshal(content, &parsed)
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		typeError, err = errors.New("a field has the wrong type"), nil
	}
	if err != nil {
		return parsed, nil, errors.New("not a JSON object")
	}
	if parsed.Type == "" {
		return parsed, nil, errors.New("'type' is missing or not a string")
	}
	return parsed, typeError, nil
}

func (m *message) login() (login, error) {
	switch {
	case !m.Protocol.present:
		return login{}, invalid("protocol")
	case !isName(m.Name):
		return login{}, invalid("name")
	case len(m.Nonce) != 32 || !consistsOf(m.Nonce, isLowerHex):
		return login{}, invalid("nonce")
	}
	id, ok := parseUUID(m.UUID)
	if !ok {
		return login{}, invalid("uuid")
	}
	mod := "unknown"
	if m.Mod != "" {
		mod = strings.Map(func(char rune) rune {
			if char < 128 && (isWord(byte(char)) || strings.ContainsRune(".+-", char)) {
				return char
			}
			return '?'
		}, m.Mod[:min(len(m.Mod), maxModLength)])
	}
	return login{profile{id, m.Name}, mod, m.Nonce, m.Proof}, nil
}

func (m *message) pat() (pat, error) {
	id, ok := parseUUID(m.Entity.UUID)
	switch {
	case !ok:
		return pat{}, invalid("entity.uuid")
	case !m.Entity.ID.present:
		return pat{}, invalid("entity.id")
	case !isEntityType(m.Entity.Type):
		return pat{}, invalid("entity.type")
	case !m.SelfID.present:
		return pat{}, invalid("selfId")
	}
	return pat{id, m.Entity.ID.value, m.Entity.Type, m.SelfID.value}, nil
}

func invalid(field string) error {
	return fmt.Errorf("'%s' is missing or not valid", field)
}

func isName(name string) bool {
	return name != "" && len(name) <= maxNameLength && consistsOf(name, isWord)
}

func isEntityType(entityType string) bool {
	namespace, path, found := strings.Cut(entityType, ":")
	return found && namespace != "" && path != "" && len(namespace) <= maxTypePartLength && len(path) <= maxTypePartLength &&
		consistsOf(namespace, isIdentifier) &&
		consistsOf(path, func(char byte) bool { return isIdentifier(char) || char == '/' })
}

func consistsOf(text string, allowed func(byte) bool) bool {
	for i := range len(text) {
		if !allowed(text[i]) {
			return false
		}
	}
	return true
}

func isLowerHex(char byte) bool {
	return '0' <= char && char <= '9' || 'a' <= char && char <= 'f'
}

func isIdentifier(char byte) bool {
	return '0' <= char && char <= '9' || 'a' <= char && char <= 'z' || char == '_' || char == '.' || char == '-'
}

func isWord(char byte) bool {
	return '0' <= char && char <= '9' || 'a' <= char && char <= 'z' || 'A' <= char && char <= 'Z' || char == '_'
}

// WebSocket frames. They are built once and sent to many players, so they are written without the WebSocket library.

const (
	opcodeText  = 0x1
	opcodeClose = 0x8
	opcodePing  = 0x9
	opcodePong  = 0xA

	finalFrame = 0x80
	// Space for the longest header in front of the payload
	headerSpace = 10
	// Longest reason of a close frame
	maxCloseReason = 123
)

var pingFrame = finishFrame(newFrame(nil), opcodePing)

// newFrame starts a frame in the buffer, the payload has to be appended.
func newFrame(buffer []byte) []byte {
	return append(buffer[:0], make([]byte, headerSpace)...)
}

// finishFrame writes the header directly in front of the payload.
func finishFrame(buffer []byte, opcode byte) []byte {
	length := len(buffer) - headerSpace
	var frame []byte
	switch {
	case length <= 125:
		frame = buffer[headerSpace-2:]
		frame[1] = byte(length)
	case length <= math.MaxUint16:
		frame = buffer[headerSpace-4:]
		frame[1] = 126
		binary.BigEndian.PutUint16(frame[2:], uint16(length))
	default:
		frame = buffer
		frame[1] = 127
		binary.BigEndian.PutUint64(frame[2:], uint64(length))
	}
	frame[0] = finalFrame | opcode
	return frame
}

func closeFrame(code int, reason string) []byte {
	frame := binary.BigEndian.AppendUint16(newFrame(nil), uint16(code))
	return finishFrame(append(frame, reason[:min(len(reason), maxCloseReason)]...), opcodeClose)
}

func challengeFrame(nonce string, onlineMode, password bool) []byte {
	return finishFrame(fmt.Appendf(newFrame(nil), `{"type":"challenge","protocol":%d,"nonce":"%s","onlineMode":%t,"password":%t}`,
		protocolVersion, nonce, onlineMode, password), opcodeText)
}

func welcomeFrame(player profile) []byte {
	return finishFrame(append(append(append(newFrame(nil), `{"type":"welcome","you":{`...), player.fields()...), "}}"...), opcodeText)
}

func playersFrame(players []profile) []byte {
	frame := append(newFrame(nil), `{"type":"players","players":[`...)
	for i, player := range players {
		if i > 0 {
			frame = append(frame, ',')
		}
		frame = append(append(append(frame, '{'), player.fields()...), '}')
	}
	return finishFrame(append(frame, "]}"...), opcodeText)
}

// fields returns the JSON fields of the player without braces.
func (p profile) fields() []byte {
	// Names from Mojang aren't checked by us, so they need escaping
	name, _ := json.Marshal(p.name)
	return append(append(p.uuid.append([]byte(`"uuid":"`)), `","name":`...), name...)
}

// appendPatFrame writes a pat to the buffer. The fields of the player are nil if the pat comes from the console.
func appendPatFrame(buffer []byte, pat pat, who []byte) []byte {
	frame := append(newFrame(buffer), `{"type":"pat","entity":{"uuid":"`...)
	frame = append(pat.entity.append(frame), `","id":`...)
	frame = append(strconv.AppendInt(frame, int64(pat.entityID), 10), `,"type":"`...)
	frame = append(append(frame, pat.entityType...), `"}`...)
	if who != nil {
		frame = append(append(append(frame, `,"who":{`...), who...), `,"id":`...)
		frame = append(strconv.AppendInt(frame, int64(pat.selfID), 10), '}')
	}
	return finishFrame(append(frame, '}'), opcodeText)
}
