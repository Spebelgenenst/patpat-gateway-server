package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type testGateway struct {
	*gateway
	commands commands
	port     int
	// Server ids which players "joined", by nickname
	joined sync.Map
	output []string
}

func startGateway(t *testing.T, onlineMode bool) *testGateway {
	t.Helper()
	started := &testGateway{}
	mojang := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		name := request.URL.Query().Get("username")
		if serverID, ok := started.joined.Load(name); !ok || serverID != request.URL.Query().Get("serverId") {
			response.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprintf(response, `{"id":"11111111222233334444555555555555","name":"%s"}`, name)
	}))
	t.Cleanup(mojang.Close)

	config := defaultConfig()
	config.Host = "127.0.0.1"
	config.Port = 0
	config.OnlineMode = onlineMode
	config.Password = testPassword
	directory := t.TempDir()
	if err := config.save(directory); err != nil {
		t.Fatal(err)
	}
	var err error
	if started.gateway, err = newGateway(directory, &mojangAPI{sessionHost: mojang.URL, apiHost: mojang.URL}); err != nil {
		t.Fatal(err)
	}
	if started.port, err = started.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(started.close)
	started.commands = commands{started.gateway, func(text string) { started.output = append(started.output, text) }}
	return started
}

func TestRelaysPatsToOthersWithVerifiedSender(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	wolf := randomUUID()
	// A client can't pretend to be somebody else, "who" is set by the gateway
	alice.send(fmt.Sprintf(`{"type":"pat","entity":{"uuid":"%s","id":42,"type":"minecraft:wolf"},"selfId":7,"who":{"name":"Eve"}}`, wolf))

	pat := bob.expect("pat")
	if pat.Entity.UUID != wolf.String() || pat.Entity.ID != 42 || pat.Entity.Type != "minecraft:wolf" {
		t.Errorf("Wrong entity: %+v", pat.Entity)
	}
	if *pat.Who != (receivedPlayer{alice.uuid.String(), "Alice", 7}) {
		t.Errorf("Wrong player: %+v", pat.Who)
	}
	// The first pat which Alice receives is the one of Bob, not her own
	alice.expectNothingBefore(bob)
}

func TestAnnouncesConnectedPlayers(t *testing.T) {
	gateway := startGateway(t, false)
	expect := func(client *testClient, names ...string) {
		t.Helper()
		var online []string
		for _, player := range client.expect("players").Players {
			online = append(online, player.Name)
		}
		if !slices.Equal(online, names) {
			t.Fatalf("%s sees %v, expected %v", client.name, online, names)
		}
	}
	bob := connectLoggedIn(t, gateway.port, "Bob")
	expect(bob, "Bob")
	alice := connectLoggedIn(t, gateway.port, "alice")
	expect(bob, "alice", "Bob")
	expect(alice, "alice", "Bob")
	alice.socket.Close()
	expect(bob, "Bob")
}

func TestRejectsWrongPassword(t *testing.T) {
	alice := connect(t, startGateway(t, false).port, "Alice")
	alice.login("wrong")
	alice.expectClose(closeWrongPassword)
}

func TestIgnoresPatsBeforeLogin(t *testing.T) {
	gateway := startGateway(t, false)
	stranger := connect(t, gateway.port, "Stranger")
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	stranger.pat(randomUUID())
	bob.expectNothingBefore(alice)
}

func TestVerifiesAccountsInOnlineMode(t *testing.T) {
	gateway := startGateway(t, true)
	alice, eve := connect(t, gateway.port, "Alice"), connect(t, gateway.port, "Eve")
	serverNonce := alice.expect("challenge").Nonce
	gateway.joined.Store("Alice", mojangServerID(serverNonce, testNonce))
	alice.loginWithNonce(testPassword, serverNonce)
	// UUID comes from Mojang and not from the client
	if id := alice.expect("welcome").You.UUID; id != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("Wrong UUID: %s", id)
	}

	eve.login(testPassword)
	eve.expectClose(closeNotVerified)
}

func TestReportsUnavailableMojang(t *testing.T) {
	gateway := startGateway(t, true)
	gateway.mojang.sessionHost = "http://127.0.0.1:1"
	alice := connect(t, gateway.port, "Alice")
	alice.login(testPassword)
	alice.expectClose(closeMojangUnavailable)
}

func TestNewConnectionReplacesOldOne(t *testing.T) {
	gateway := startGateway(t, false)
	first, second := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Alice")
	bob := connectLoggedIn(t, gateway.port, "Bob")
	first.expectClose(closeReplaced)
	second.pat(randomUUID())
	bob.expect("pat")
	if online := len(gateway.onlinePlayers()); online != 2 {
		t.Errorf("%d players are online", online)
	}
}

func TestLimitsPlayers(t *testing.T) {
	gateway := startGateway(t, false)
	gateway.changeConfig(func(config *config) { config.MaxPlayers = 1 })
	connectLoggedIn(t, gateway.port, "Alice")
	bob := connect(t, gateway.port, "Bob")
	bob.login(testPassword)
	bob.expectClose(closeGatewayFull)
	// Can still replace the own connection
	connectLoggedIn(t, gateway.port, "Alice")
}

func TestLimitsUnauthenticatedConnections(t *testing.T) {
	gateway := startGateway(t, false)
	for range maxUnauthenticated {
		connect(t, gateway.port, "Stranger").expect("challenge")
	}
	connect(t, gateway.port, "Stranger").expectClose(closeGatewayFull)
}

func TestAppliesPlayerList(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	carl := connectLoggedIn(t, gateway.port, "Carl")
	gateway.commands.execute("patpat list set blacklist")
	gateway.commands.execute("list add alice")
	alice.pat(randomUUID())
	carl.expectNothingBefore(bob)

	gateway.commands.execute("list set WHITELIST")
	wolf := randomUUID()
	bob.pat(randomUUID())
	// Bob's pat is ignored and doesn't arrive first
	time.Sleep(100 * time.Millisecond)
	alice.pat(wolf)
	if pat := carl.expect("pat"); pat.Entity.UUID != wolf.String() {
		t.Errorf("Pat of %s was relayed", pat.Who.Name)
	}
	content, _ := os.ReadFile(filepath.Join(gateway.directory, playerListFilename))
	if string(content) != alice.uuid.String()+" Alice\n" {
		t.Errorf("Wrong player list: %s", content)
	}
}

func TestAppliesRateLimit(t *testing.T) {
	gateway := startGateway(t, false)
	gateway.commands.execute("ratelimit set limit 3")
	gateway.commands.execute("ratelimit set interval 1hour")
	gateway.commands.execute("ratelimit enable")
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	carl := connectLoggedIn(t, gateway.port, "Carl")
	for range 10 {
		alice.pat(randomUUID())
	}
	for range 3 {
		if pat := carl.expect("pat"); pat.Who.Name != "Alice" {
			t.Fatalf("Pat is from %s", pat.Who.Name)
		}
	}
	carl.expectNothingBefore(bob)
	gateway.commands.execute("ratelimit info alice")
	if last := gateway.output[len(gateway.output)-1]; last != "Alice has 0 pats left" {
		t.Error(last)
	}
}

func TestPatsAndKicksFromConsole(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	gateway.commands.execute("pat Alice")
	if pat := alice.expect("pat"); pat.Entity.UUID != alice.uuid.String() || pat.Entity.ID != -1 || pat.Who != nil {
		t.Errorf("Wrong pat: %+v", pat)
	}
	gateway.commands.execute("pat alice bob")
	if pat := alice.expect("pat"); pat.Who == nil || *pat.Who != (receivedPlayer{bob.uuid.String(), "Bob", -1}) {
		t.Errorf("Wrong player: %+v", pat.Who)
	}
	gateway.commands.execute("kick Alice")
	alice.expectClose(closeKicked)
}

func TestClosesOnInvalidMessages(t *testing.T) {
	gateway := startGateway(t, false)
	entity := func(uuid, id, entityType string) string {
		return fmt.Sprintf(`{"type":"pat","selfId":1,"entity":{"uuid":"%s","id":%s,"type":"%s"}}`, uuid, id, entityType)
	}
	id := randomUUID().String()
	for _, message := range []string{
		"", "no json", "[]", "{}", "null", strings.Repeat("[", 4000), `{"type":1}`, `{"type":"pat"}`, `{"type":"pat","entity":1}`,
		entity("x", "1", "minecraft:wolf"), entity(id, "1e99", "minecraft:wolf"), entity(id, "2147483648", "minecraft:wolf"),
		entity(id, `"1"`, "minecraft:wolf"), entity(id, "null", "minecraft:wolf"), entity(id, "1", "wolf"), entity(id, "1", "a:§c"),
		`{"type":"pat","entity":{"uuid":"` + id + `","id":1,"type":"minecraft:wolf"}}`,
	} {
		alice := connectLoggedIn(t, gateway.port, "Alice")
		alice.send(message)
		alice.expectClose(closeProtocolError)
	}
	outdated := connect(t, gateway.port, "Alice")
	outdated.send(`{"type":"login","protocol":2}`)
	outdated.expectClose(closeProtocolError)
	// Nicknames end up in logs and chats, so formatting codes and line breaks must not get through
	evil := connect(t, gateway.port, "a\n§cEvil")
	evil.login(testPassword)
	evil.expectClose(closeProtocolError)
}

func TestIgnoresUnknownMessages(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	alice.send(`{"type":"unknown","entity":"something else","new":[1]}`)
	bob.expectNothingBefore(alice)
}

func TestRejectsHugeMessages(t *testing.T) {
	gateway := startGateway(t, false)
	for _, length := range []int{maxMessageSize + 1, 100_000} {
		// Is split into frames with the size of the buffer
		for _, bufferSize := range []int{1000, maxMessageSize, 200_000} {
			dialer := websocket.Dialer{WriteBufferSize: bufferSize}
			socket, _, err := dialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d", gateway.port), nil)
			if err != nil {
				t.Fatal(err)
			}
			client := &testClient{t: t, name: fmt.Sprint(length, " in frames of ", bufferSize), socket: socket}
			client.send(strings.Repeat(" ", length))
			client.expectClose(websocket.CloseMessageTooBig)
			socket.Close()
		}
	}
}

func TestAcceptsLongestMessage(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	message := fmt.Sprintf(`{"type":"pat","entity":{"uuid":"%s","id":42,"type":"minecraft:wolf"},"selfId":7}`, randomUUID())
	alice.send(message + strings.Repeat(" ", maxMessageSize-len(message)))
	bob.expect("pat")
}

func TestDisconnectsFloodingClients(t *testing.T) {
	gateway := startGateway(t, false)
	alice, bob := connectLoggedIn(t, gateway.port, "Alice"), connectLoggedIn(t, gateway.port, "Bob")
	for range kickMessagesPerSecond + 1 {
		alice.pat(randomUUID())
	}
	alice.expectClose(closeTooManyMessages)
	pats := 0
	for bob.expect("players"); ; pats++ {
		bob.socket.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		if _, _, err := bob.socket.ReadMessage(); err != nil {
			break
		}
	}
	// One second can end while the messages arrive
	if pats > 2*maxMessagesPerSecond+1 {
		t.Errorf("%d pats were relayed", pats)
	}
}

// A client which doesn't read anything must not slow down others or fill the memory.
func TestSurvivesStuckClient(t *testing.T) {
	gateway := startGateway(t, false)
	stuck, bob := connectLoggedIn(t, gateway.port, "Stuck"), connectLoggedIn(t, gateway.port, "Bob")
	gateway.mu.RLock()
	session := gateway.players[stuck.uuid]
	gateway.mu.RUnlock()

	entity := pat{randomUUID(), 1, "minecraft:" + strings.Repeat("x", maxTypePartLength), 1}
	start := time.Now()
	for range 100_000 {
		gateway.relay(entity, nil, gateway.players[bob.uuid])
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Relaying took %s", took)
	}
	session.mu.Lock()
	if len(session.pending) > maxPendingPats {
		t.Errorf("%d bytes are waiting", len(session.pending))
	}
	session.mu.Unlock()
	alice := connectLoggedIn(t, gateway.port, "Alice")
	bob.expectNothingBefore(alice)
}

func TestClosesConnectionsOnShutdown(t *testing.T) {
	gateway := startGateway(t, false)
	alice := connectLoggedIn(t, gateway.port, "Alice")
	done := make(chan struct{})
	go func() {
		gateway.gateway.close()
		close(done)
	}()
	alice.expectClose(websocket.CloseGoingAway)
	alice.socket.Close()
	<-done
	if _, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d", gateway.port)); err == nil {
		t.Error("Gateway still listens")
	}
}

func TestReportsUsedPort(t *testing.T) {
	first := startGateway(t, false)
	config := defaultConfig()
	config.Host = "127.0.0.1"
	config.Port = first.port
	directory := t.TempDir()
	config.save(directory)
	second, err := newGateway(directory, newMojangAPI())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.start(); err == nil {
		t.Error("Started twice on the same port")
	}
}

func TestReload(t *testing.T) {
	gateway := startGateway(t, false)
	file := filepath.Join(gateway.directory, configFilename)
	os.WriteFile(file, []byte(`{"password":"new","maxPlayers":7}`), 0o600)
	gateway.commands.execute("reload")
	if config := gateway.config(); config.Password != "new" || config.MaxPlayers != 7 {
		t.Errorf("Wrong config: %+v", config)
	}
	os.WriteFile(file, []byte(`{`), 0o600)
	gateway.commands.execute("reload")
	if config := gateway.config(); config.Password != "new" {
		t.Error("Invalid config was applied")
	}
}
