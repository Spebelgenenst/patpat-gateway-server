package main

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const (
	maxUnauthenticated = 32
	shutdownTimeout    = time.Second
)

// gateway relays pats between all connected players.
//
// It doesn't know on which Minecraft server the players are. It sends every pat to everybody else and the mod shows
// it only if the patted entity exists in the world of the receiver.
type gateway struct {
	directory     string
	currentConfig atomic.Pointer[config]
	playerList    *playerList
	rateLimiter   *rateLimiter
	mojang        *mojangAPI

	http            http.Server
	upgrader        websocket.Upgrader
	unauthenticated atomic.Int32
	sessions        sync.WaitGroup
	stop            context.CancelFunc

	mu sync.RWMutex
	// Everybody who is logged in
	players map[uuid]*session
}

func newGateway(directory string, mojang *mojangAPI) (*gateway, error) {
	loaded, err := loadConfig(directory)
	if err != nil {
		return nil, err
	}
	list, err := loadPlayerList(directory)
	if err != nil {
		return nil, err
	}
	g := &gateway{
		directory:   directory,
		playerList:  list,
		rateLimiter: newRateLimiter(loaded.RateLimit),
		mojang:      mojang,
		players:     map[uuid]*session{},
		upgrader: websocket.Upgrader{
			ReadBufferSize: 512,
			// We write frames by ourselves, so no session needs a buffer for it
			WriteBufferPool: &sync.Pool{},
			WriteBufferSize: 512,
		},
	}
	g.http = http.Server{
		Handler:        http.HandlerFunc(g.accept),
		ReadTimeout:    loginTimeout,
		MaxHeaderBytes: maxMessageSize,
		ErrorLog:       log.New(io.Discard, "", 0),
	}
	g.setConfig(loaded)
	return g, nil
}

// start returns the port on which the gateway listens.
func (g *gateway) start() (int, error) {
	host := g.config().Host
	if host == "0.0.0.0" {
		// Includes IPv6
		host = ""
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(g.config().Port)))
	if err != nil {
		return 0, fmt.Errorf("Failed to listen on %s:%d: %w", g.config().Host, g.config().Port, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.stop = cancel
	go g.ping(ctx)
	go func() {
		if err := g.http.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			logError("Gateway stopped: %s", err)
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func (g *gateway) close() {
	g.stop()
	g.http.Close()
	g.mu.RLock()
	for _, s := range g.players {
		s.close(websocket.CloseGoingAway, "Gateway is shutting down")
	}
	g.mu.RUnlock()

	finished := make(chan struct{})
	go func() {
		g.sessions.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(shutdownTimeout):
	}
}

func (g *gateway) config() *config {
	return g.currentConfig.Load()
}

// reload applies changes of the config files, only host and port need a restart.
func (g *gateway) reload() error {
	loaded, err := loadConfig(g.directory)
	if err != nil {
		return err
	}
	if err := g.playerList.reload(); err != nil {
		return err
	}
	g.setConfig(loaded)
	return nil
}

// changeConfig applies and saves a change.
func (g *gateway) changeConfig(change func(*config)) error {
	changed := *g.config()
	change(&changed)
	if err := changed.save(g.directory); err != nil {
		return err
	}
	g.setConfig(&changed)
	return nil
}

func (g *gateway) setConfig(config *config) {
	g.currentConfig.Store(config)
	g.rateLimiter.reload(config.RateLimit)
	debugEnabled.Store(config.Debug)
}

// ping lets us notice dead connections and keeps routers from forgetting idle ones.
func (g *gateway) ping(ctx context.Context) {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			g.mu.RLock()
			for _, s := range g.players {
				s.send(pingFrame)
			}
			g.mu.RUnlock()
		}
	}
}

func (g *gateway) accept(response http.ResponseWriter, request *http.Request) {
	socket, err := g.upgrader.Upgrade(response, request, nil)
	if err != nil {
		logDebug("Invalid connection from %s: %s", request.RemoteAddr, err)
		return
	}
	// The HTTP server can forget everything about the connection as soon as we return
	g.sessions.Add(1)
	go func() {
		defer g.sessions.Done()
		g.run(newSession(socket))
	}()
}

func (g *gateway) run(s *session) {
	defer s.finish()
	if !g.login(s) {
		return
	}
	defer g.remove(s)
	g.handleReadError(s, s.read(func(content []byte) bool {
		g.handleMessage(s, content)
		return true
	}))
}

// login returns true if the player is connected afterwards.
func (g *gateway) login(s *session) bool {
	defer g.unauthenticated.Add(-1)
	if g.unauthenticated.Add(1) > maxUnauthenticated {
		s.close(closeGatewayFull, "Too many connections")
		return false
	}
	current := g.config()
	s.send(challengeFrame(s.nonce, current.OnlineMode, current.Password != ""))

	var received *login
	err := s.read(func(content []byte) bool {
		if parsed, ok := g.parse(s, content); ok && parsed.Type == "login" {
			received = g.readLogin(s, &parsed)
		}
		return received == nil
	})
	if received == nil {
		g.handleReadError(s, err)
		return false
	}

	player := g.verify(s, received, current)
	return player != nil && g.add(s, *player, received.mod)
}

// readLogin returns nil if the login isn't valid.
func (g *gateway) readLogin(s *session, received *message) *login {
	if received.Protocol.present && received.Protocol.value != protocolVersion {
		// Other fields may look different in other versions
		reason := "Your mod is outdated"
		if received.Protocol.value > protocolVersion {
			reason = "The gateway is outdated"
		}
		s.close(closeProtocolError, reason)
		return nil
	}
	login, err := received.login()
	if err != nil {
		g.closeInvalid(s, err)
		return nil
	}
	return &login
}

// verify returns nil if the login isn't valid. It blocks until Mojang answered.
func (g *gateway) verify(s *session, login *login, current *config) *profile {
	name, address := login.player.name, s.conn.RemoteAddr()
	if current.Password != "" {
		expected := passwordProof(current.Password, s.nonce, login.nonce, name)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(login.proof)) != 1 {
			logInfo("%s tried to connect with a wrong password from %s", name, address)
			s.close(closeWrongPassword, "Wrong password")
			return nil
		}
	}
	if !current.OnlineMode {
		return &login.player
	}

	player, err := g.mojang.hasJoined(name, mojangServerID(s.nonce, login.nonce))
	if err != nil {
		logWarn("Failed to verify %s: %s", name, err)
		s.close(closeMojangUnavailable, "Mojang session servers are unavailable")
		return nil
	}
	if player == nil {
		logInfo("Mojang didn't confirm the account of %s from %s", name, address)
		s.close(closeNotVerified, "Failed to verify your Minecraft account")
	}
	return player
}

func (g *gateway) add(s *session, player profile, mod string) bool {
	g.mu.Lock()
	previous := g.players[player.uuid]
	if previous == nil && len(g.players) >= g.config().MaxPlayers {
		g.mu.Unlock()
		s.close(closeGatewayFull, "The gateway is full")
		return false
	}
	s.setPlayer(player)
	g.players[player.uuid] = s
	s.send(welcomeFrame(player))
	g.announcePlayers()
	online := len(g.players)
	g.mu.Unlock()

	if previous != nil {
		previous.close(closeReplaced, "Connected from another game")
	}
	logInfo("%s connected (mod %s), %d online", player.name, mod, online)
	return true
}

func (g *gateway) remove(s *session) {
	g.mu.Lock()
	// The player can already have a newer connection
	removed := g.players[s.player.uuid] == s
	if removed {
		delete(g.players, s.player.uuid)
		g.announcePlayers()
	}
	online := len(g.players)
	g.mu.Unlock()

	if removed {
		g.rateLimiter.removeFull()
		logInfo("%s disconnected, %d online", s.player.name, online)
	}
}

// announcePlayers needs the lock, otherwise clients could receive an outdated list last.
func (g *gateway) announcePlayers() {
	frame := playersFrame(sortedPlayers(g.players))
	for _, s := range g.players {
		s.send(frame)
	}
}

func (g *gateway) handleMessage(s *session, content []byte) {
	parsed, ok := g.parse(s, content)
	// Unknown types are ignored, so that newer mods can send optional messages
	if !ok || parsed.Type != "pat" {
		return
	}
	received, err := parsed.pat()
	if err != nil {
		g.closeInvalid(s, err)
		return
	}
	g.handlePat(s, received)
}

// parse returns false if the message has to be ignored.
func (g *gateway) parse(s *session, content []byte) (message, bool) {
	messages := s.countMessage()
	if messages > kickMessagesPerSecond {
		s.close(closeTooManyMessages, "Too many messages")
		return message{}, false
	}
	if messages > maxMessagesPerSecond {
		return message{}, false
	}
	parsed, typeError, err := parseMessage(content)
	if err == nil && (parsed.Type == "pat" || parsed.Type == "login") {
		err = typeError
	}
	if err != nil {
		g.closeInvalid(s, err)
		return message{}, false
	}
	return parsed, true
}

func (g *gateway) closeInvalid(s *session, err error) {
	logDebug("Invalid message from %s: %s", s.describe(), err)
	s.close(closeProtocolError, "Invalid message: "+err.Error())
}

func (g *gateway) handleReadError(s *session, err error) {
	var closed *websocket.CloseError
	var network net.Error
	switch {
	case err == nil || errors.As(err, &closed):
	case strings.HasPrefix(err.Error(), "websocket: "):
		// The library already sent the reason to the client
		s.closeWritten()
	case errors.As(err, &network) && network.Timeout() && s.player.name == "":
		s.close(closeLoginTimeout, "Login took too long")
	default:
		logDebug("Connection error from %s: %s", s.describe(), err)
	}
}

func (g *gateway) handlePat(s *session, pat pat) {
	if pat.entity == s.player.uuid {
		return
	}
	if !g.isAllowedByList(s.player.uuid) {
		logDebug("Ignored pat from %s: not allowed by the player list", s.player.name)
		return
	}
	if !g.rateLimiter.tryPat(s.player.uuid) {
		logDebug("Ignored pat from %s: rate limit", s.player.name)
		return
	}
	if debugEnabled.Load() {
		logDebug("%s patted %s %s", s.player.name, pat.entityType, pat.entity)
	}
	g.relay(pat, s.fields, s)
}

// relay sends a pat to everybody except one player.
func (g *gateway) relay(pat pat, who []byte, except *session) {
	var buffer [512]byte
	frame := appendPatFrame(buffer[:0], pat, who)
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, receiver := range g.players {
		if receiver != except {
			receiver.sendPat(frame)
		}
	}
}

func (g *gateway) isAllowedByList(player uuid) bool {
	switch g.config().ListMode {
	case listWhitelist:
		return g.playerList.contains(player)
	case listBlacklist:
		return !g.playerList.contains(player)
	default:
		return true
	}
}

// patFromConsole shows a pat to everybody, without the checks for pats of players. The second player can be nil.
func (g *gateway) patFromConsole(patted profile, who *profile) {
	var fields []byte
	if who != nil {
		fields = who.fields()
	}
	g.relay(pat{patted.uuid, unknownEntityID, "minecraft:player", unknownEntityID}, fields, nil)
}

func (g *gateway) kick(player uuid) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if s := g.players[player]; s != nil {
		s.close(closeKicked, "Kicked from the gateway")
	}
}

func (g *gateway) onlinePlayers() []profile {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return sortedPlayers(g.players)
}

func sortedPlayers(sessions map[uuid]*session) []profile {
	players := make([]profile, 0, len(sessions))
	for _, s := range sessions {
		players = append(players, s.player)
	}
	slices.SortFunc(players, func(a, b profile) int { return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)) })
	return players
}
