package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// profile is a Minecraft account.
type profile struct {
	uuid uuid
	name string
}

func (p profile) matches(nameOrUUID string) bool {
	return strings.EqualFold(p.name, nameOrUUID) || strings.EqualFold(p.uuid.String(), nameOrUUID)
}

// mojangAPI has the two requests which the gateway needs.
type mojangAPI struct {
	client      http.Client
	sessionHost string
	apiHost     string
}

func newMojangAPI() *mojangAPI {
	return &mojangAPI{
		client:      http.Client{Timeout: 10 * time.Second},
		sessionHost: "https://sessionserver.mojang.com",
		apiHost:     "https://api.mojang.com",
	}
}

// hasJoined checks that the player joined the server id with their account. Returns nil if Mojang doesn't confirm it
// and an error if Mojang can't be reached.
func (m *mojangAPI) hasJoined(name, serverID string) (*profile, error) {
	return m.getProfile(m.sessionHost + "/session/minecraft/hasJoined?username=" + url.QueryEscape(name) + "&serverId=" + url.QueryEscape(serverID))
}

// findPlayer looks up a player by the nickname, returns nil if there is none.
func (m *mojangAPI) findPlayer(name string) (*profile, error) {
	return m.getProfile(m.apiHost + "/users/profiles/minecraft/" + url.PathEscape(name))
}

func (m *mojangAPI) getProfile(url string) (*profile, error) {
	response, err := m.client.Get(url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent, http.StatusForbidden, http.StatusNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("Mojang answered with status %d", response.StatusCode)
	}
	var body struct{ ID, Name string }
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("Mojang sent an invalid answer: %w", err)
	}
	id, ok := parseUUIDDigits(strings.ReplaceAll(body.ID, "-", ""))
	if !ok || body.Name == "" {
		return nil, fmt.Errorf("Mojang sent an invalid profile")
	}
	return &profile{id, body.Name}, nil
}

// Hashes used during login. The mod contains the same code, see PROTOCOL.md.

func randomNonce() string {
	bytes := make([]byte, 16)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

// mojangServerID is the server id for the Mojang session check. Both sides contribute randomness and the result is a
// hash, so a malicious gateway can't choose a value that would let it log in to another Minecraft server as the player.
func mojangServerID(serverNonce, clientNonce string) string {
	hash := sha1.Sum([]byte("patpat-gateway:" + serverNonce + ":" + clientNonce))
	return hex.EncodeToString(hash[:])
}

// passwordProof proves knowledge of the password without sending it.
func passwordProof(password, serverNonce, clientNonce, playerName string) string {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write([]byte(serverNonce + ":" + clientNonce + ":" + playerName))
	return hex.EncodeToString(mac.Sum(nil))
}
