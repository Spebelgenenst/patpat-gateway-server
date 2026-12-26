package main

import (
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	maxMessageSize = 4096
	loginTimeout   = 20 * time.Second
	pingInterval   = 30 * time.Second
	// Two pings can get lost
	pongTimeout  = 75 * time.Second
	writeTimeout = 10 * time.Second
	// How long the other side has to answer a close frame
	closeTimeout = 3 * time.Second

	// More messages are ignored, the mod itself allows only 5 pats per second (more in the PvP mode).
	maxMessagesPerSecond  = 40
	kickMessagesPerSecond = 400

	// Clients which receive too slowly miss pats if this many bytes are waiting, and are disconnected at the hard limit.
	maxPendingPats  = 64 << 10
	maxPendingBytes = 1 << 20
	// Bigger buffers aren't kept
	maxSpareBuffer = 4 << 10
)

// readBuffer has one more byte than the longest message, so that we always notice the end of it.
type readBuffer [maxMessageSize + 1]byte

var readBuffers = sync.Pool{New: func() any { return new(readBuffer) }}

// session is one connected client. One goroutine reads from it, and another one exists only while there is something
// to write.
type session struct {
	socket *websocket.Conn
	conn   net.Conn
	nonce  string

	// Set by a successful login, before other goroutines can see the session
	player profile
	fields []byte

	// Only used by the reading goroutine
	windowStart      time.Time
	messagesInWindow int

	mu sync.Mutex
	// Frames which have to be written. Everything that arrives during a write is written at once afterwards.
	pending []byte
	spare   []byte
	writing bool
	// There is a close frame, nothing can be written after it
	closing bool
}

func newSession(socket *websocket.Conn) *session {
	s := &session{socket: socket, conn: socket.NetConn(), nonce: randomNonce(), windowStart: time.Now()}
	socket.SetReadLimit(maxMessageSize)
	socket.SetReadDeadline(time.Now().Add(loginTimeout))
	socket.SetPongHandler(func(string) error {
		s.extendDeadline()
		return nil
	})
	socket.SetPingHandler(func(data string) error {
		s.sendPat(finishFrame(append(newFrame(nil), data...), opcodePong))
		return nil
	})
	socket.SetCloseHandler(func(code int, _ string) error {
		if code == websocket.CloseNoStatusReceived {
			code = websocket.CloseNormalClosure
		}
		s.close(code, "")
		return nil
	})
	return s
}

func (s *session) setPlayer(player profile) {
	s.mu.Lock()
	s.player = player
	s.fields = player.fields()
	s.mu.Unlock()
	s.extendDeadline()
}

func (s *session) describe() string {
	if s.player.name != "" {
		return s.player.name
	}
	return s.conn.RemoteAddr().String()
}

// extendDeadline is called for signs of life after the login.
func (s *session) extendDeadline() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.player.name != "" && !s.closing {
		s.socket.SetReadDeadline(time.Now().Add(pongTimeout))
	}
}

// countMessage returns how many messages the client sent during the current second, including this one.
func (s *session) countMessage() int {
	if now := time.Now(); now.Sub(s.windowStart) >= time.Second {
		s.windowStart = now
		s.messagesInWindow = 0
	}
	s.messagesInWindow++
	return s.messagesInWindow
}

// read calls the handler for each message until it returns false or the connection is closed by one of both sides.
func (s *session) read(handle func(content []byte) bool) error {
	for !s.isClosing() {
		messageType, reader, err := s.socket.NextReader()
		if err != nil {
			return err
		}
		if messageType != websocket.TextMessage {
			continue
		}
		// Taken after the message arrived, so waiting clients don't need a buffer
		buffer := readBuffers.Get().(*readBuffer)
		length, err := io.ReadFull(reader, buffer[:])
		proceed := false
		// Both mean that the message ended before the buffer was full
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			err = nil
			proceed = handle(buffer[:length])
		}
		readBuffers.Put(buffer)
		if !proceed {
			return err
		}
	}
	return nil
}

// finish has to be called when nothing is read anymore. It waits until the client received the close frame: closing
// the connection while there is unread data would discard it.
func (s *session) finish() {
	if s.isClosing() {
		s.conn.SetReadDeadline(time.Now().Add(closeTimeout))
		io.Copy(io.Discard, s.conn)
	}
	s.conn.Close()
}

func (s *session) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

// send never blocks. The frame isn't used afterwards.
func (s *session) send(frame []byte) {
	s.enqueue(frame, maxPendingBytes, false)
}

// sendPat is for frames which aren't important enough to wait for a slow client.
func (s *session) sendPat(frame []byte) {
	s.enqueue(frame, maxPendingPats, false)
}

// close sends a close frame, everything after it is ignored.
func (s *session) close(code int, reason string) {
	s.enqueue(closeFrame(code, reason), maxPendingBytes, true)
}

// closeWritten is used if the WebSocket library already wrote a close frame.
func (s *session) closeWritten() {
	s.enqueue(nil, maxPendingBytes, true)
}

func (s *session) enqueue(frame []byte, limit int, closing bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return
	}
	if len(s.pending)+len(frame) > limit {
		if limit == maxPendingBytes {
			s.closing = true
			s.pending = nil
			s.conn.Close()
		}
		return
	}
	s.pending = append(s.pending, frame...)
	s.closing = closing
	if !s.writing {
		s.writing = true
		go s.write()
	}
}

func (s *session) write() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.pending) > 0 {
		buffer := s.pending
		s.pending, s.spare = s.spare[:0], nil
		s.mu.Unlock()

		s.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		_, err := s.conn.Write(buffer)

		s.mu.Lock()
		if err != nil {
			s.closing = true
			s.pending = nil
			s.conn.Close()
		} else if cap(buffer) <= maxSpareBuffer {
			s.spare = buffer
		}
	}
	s.writing = false
	// Only one of both buffers is needed when there is nothing to do
	if cap(s.pending) == 0 {
		s.pending = s.spare[:0]
	}
	s.spare = nil
	if s.closing {
		if conn, ok := s.conn.(*net.TCPConn); ok {
			conn.CloseWrite()
		}
	}
}
