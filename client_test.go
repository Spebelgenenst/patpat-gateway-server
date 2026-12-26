package main

import (
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	testPassword = "sécret pass"
	testNonce    = "00112233445566778899aabbccddeeff"
)

type received struct {
	Type    string
	Nonce   string
	You     receivedPlayer
	Players []receivedPlayer
	Entity  struct {
		UUID string
		ID   int
		Type string
	}
	Who *receivedPlayer
}

type receivedPlayer struct {
	UUID string
	Name string
	ID   int
}

// testClient talks to the gateway like the mod does.
type testClient struct {
	t      *testing.T
	name   string
	uuid   uuid
	socket *websocket.Conn
}

func connect(t *testing.T, port int, name string) *testClient {
	t.Helper()
	socket, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { socket.Close() })
	return &testClient{t, name, uuid(md5.Sum([]byte(name))), socket}
}

func connectLoggedIn(t *testing.T, port int, name string) *testClient {
	t.Helper()
	client := connect(t, port, name)
	client.login(testPassword)
	client.expect("welcome")
	return client
}

func (c *testClient) login(password string) {
	c.t.Helper()
	c.loginWithNonce(password, c.expect("challenge").Nonce)
}

func (c *testClient) loginWithNonce(password, serverNonce string) {
	name, _ := json.Marshal(c.name)
	c.send(fmt.Sprintf(`{"type":"login","protocol":1,"mod":"1.3.3","name":%s,"uuid":"%s","nonce":"%s","proof":"%s"}`,
		name, c.uuid, testNonce, passwordProof(password, serverNonce, testNonce, c.name)))
}

func (c *testClient) send(text string) {
	c.t.Helper()
	if err := c.socket.WriteMessage(websocket.TextMessage, []byte(text)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *testClient) pat(entity uuid) {
	c.t.Helper()
	c.send(fmt.Sprintf(`{"type":"pat","entity":{"uuid":"%s","id":42,"type":"minecraft:wolf"},"selfId":7}`, entity))
}

// expect waits for the next message of the type and skips others.
func (c *testClient) expect(messageType string) received {
	c.t.Helper()
	c.socket.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var message received
		if err := c.socket.ReadJSON(&message); err != nil {
			c.t.Fatalf("%s didn't receive %s: %s", c.name, messageType, err)
		}
		if message.Type == messageType {
			return message
		}
	}
}

func (c *testClient) expectClose(code int) {
	c.t.Helper()
	c.socket.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, _, err := c.socket.ReadMessage()
		var closed *websocket.CloseError
		if errors.As(err, &closed) {
			if closed.Code != code {
				c.t.Fatalf("%s was closed with %d, expected %d", c.name, closed.Code, code)
			}
			return
		}
		if err != nil {
			c.t.Fatalf("%s wasn't closed with %d: %s", c.name, code, err)
		}
	}
}

// expectNothingBefore lets the sender pat a marker entity and checks that no other pat arrives before.
func (c *testClient) expectNothingBefore(markerSender *testClient) {
	c.t.Helper()
	marker := randomUUID()
	markerSender.pat(marker)
	if pat := c.expect("pat"); pat.Entity.UUID != marker.String() {
		c.t.Fatal("Unexpected pat was relayed")
	}
}

func randomUUID() uuid {
	id, _ := parseUUIDDigits(randomNonce())
	return id
}
