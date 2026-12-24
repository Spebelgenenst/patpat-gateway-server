package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCreatesConfigWithRandomPassword(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "new")
	created, err := loadConfig(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(created.Password) != 16 || !created.OnlineMode {
		t.Errorf("Wrong defaults: %+v", created)
	}
	loaded, err := loadConfig(directory)
	if err != nil {
		t.Fatal(err)
	}
	if *loaded != *created {
		t.Errorf("Loaded %+v instead of %+v", loaded, created)
	}
}

func TestReadsConfigOfOlderVersions(t *testing.T) {
	directory := t.TempDir()
	// Written by version 1.0.0
	os.WriteFile(filepath.Join(directory, configFilename), []byte(`{
  "host": "127.0.0.1",
  "port": 1234,
  "onlineMode": false,
  "password": "a<b>&",
  "maxPlayers": 5,
  "debug": true,
  "listMode": "WHITELIST",
  "rateLimit": {
    "enabled": true,
    "tokenLimit": 3,
    "tokenIncrement": 2,
    "tokenInterval": "5min"
  }
}
`), 0o600)
	loaded, err := loadConfig(directory)
	if err != nil {
		t.Fatal(err)
	}
	if *loaded != (config{"127.0.0.1", 1234, false, "a<b>&", 5, true, listWhitelist, rateLimitConfig{true, 3, 2, interval{5, "min"}}}) {
		t.Errorf("Wrong config: %+v", loaded)
	}
}

func TestUsesDefaultsForMissingOptions(t *testing.T) {
	directory := t.TempDir()
	os.WriteFile(filepath.Join(directory, configFilename), []byte(`{"port": 1234, "rateLimit": {"enabled": true}}`), 0o600)
	loaded, err := loadConfig(directory)
	if err != nil {
		t.Fatal(err)
	}
	expected := defaultConfig()
	expected.Port = 1234
	expected.RateLimit.Enabled = true
	if *loaded != expected {
		t.Errorf("Wrong config: %+v", loaded)
	}
}

func TestRejectsInvalidConfigs(t *testing.T) {
	directory := t.TempDir()
	for _, content := range []string{"", "{", `{"port": 70000}`, `{"listMode": "NOPE"}`, `{"maxPlayers": 0}`,
		`{"rateLimit": {"tokenInterval": "5 bananas"}}`, `{"rateLimit": {"tokenInterval": "0sec"}}`, `{"rateLimit": {"tokenLimit": 0}}`} {
		os.WriteFile(filepath.Join(directory, configFilename), []byte(content), 0o600)
		if _, err := loadConfig(directory); err == nil {
			t.Errorf("Accepted %s", content)
		}
	}
}

func TestParsesIntervals(t *testing.T) {
	for text, expected := range map[string]time.Duration{"15": 15 * time.Second, "20m": 20 * time.Minute, "2days": 48 * time.Hour, " 1Hour ": time.Hour} {
		if parsed, err := parseInterval(text); err != nil || parsed.duration() != expected {
			t.Errorf("%s was parsed as %s, %v", text, parsed, err)
		}
	}
	for _, text := range []string{"", "abc", "-1", "1week", "999999999day"} {
		if _, err := parseInterval(text); err == nil {
			t.Errorf("Accepted %s", text)
		}
	}
}

// The mod has a test with the same values, both sides must calculate the same hashes.
func TestCalculatesKnownHashes(t *testing.T) {
	serverNonce, clientNonce := "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
	if id := mojangServerID(serverNonce, clientNonce); id != "4d73c888f90e50f21e27b7f4c98b8b85baf29fa5" {
		t.Error(id)
	}
	if proof := passwordProof("pässword", serverNonce, clientNonce, "Alice"); proof != "62eac4b770a537bd292db8c2776bafd9e94ee5129965db386a27b789ca7eb297" {
		t.Error(proof)
	}
}

func TestPlayerList(t *testing.T) {
	directory := t.TempDir()
	alice, bob := randomUUID(), randomUUID()
	os.WriteFile(filepath.Join(directory, playerListFilename), []byte(alice.String()+" Alice\r\n\nnonsense Eve\n"+bob.String()+"\n"), 0o600)
	list, err := loadPlayerList(directory)
	if err != nil {
		t.Fatal(err)
	}
	if !list.contains(alice) || !list.contains(bob) || len(list.names()) != 2 {
		t.Errorf("Wrong players: %v", list.names())
	}
	if added, _ := list.add(profile{alice, "Alice"}); added {
		t.Error("Added Alice twice")
	}
	if added, _ := list.add(profile{bob, "Bob"}); !added {
		t.Error("Didn't rename Bob")
	}
	if removed, _ := list.remove("ALICE"); !removed || list.contains(alice) {
		t.Error("Didn't remove Alice")
	}
	content, _ := os.ReadFile(filepath.Join(directory, playerListFilename))
	if string(content) != bob.String()+" Bob\n" {
		t.Errorf("Wrong file: %s", content)
	}
}

func TestRateLimiterRefills(t *testing.T) {
	now := time.Now()
	limiter := newRateLimiter(rateLimitConfig{true, 5, 2, interval{10, "sec"}})
	limiter.now = func() time.Time { return now }
	player := randomUUID()
	patAll := func() (pats int) {
		for limiter.tryPat(player) {
			pats++
		}
		return pats
	}
	for _, step := range []struct {
		wait     time.Duration
		expected int
	}{{0, 5}, {9 * time.Second, 0}, {time.Second, 2}, {25 * time.Second, 4}, {5 * time.Second, 2}, {1000 * time.Hour, 5}} {
		now = now.Add(step.wait)
		if pats := patAll(); pats != step.expected {
			t.Errorf("%d pats after %s, expected %d", pats, step.wait, step.expected)
		}
	}
	limiter.removeFull()
	if len(limiter.buckets) != 1 {
		t.Error("Forgot a player without tokens")
	}
	now = now.Add(time.Hour)
	limiter.removeFull()
	if len(limiter.buckets) != 0 {
		t.Error("Didn't forget a full bucket")
	}
}
