package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const playerListFilename = "player-list.txt"

// playerList is the player-list.txt, one "uuid nickname" pair per line, same format as in the PatPat plugin.
type playerList struct {
	file string

	mu      sync.RWMutex
	players []profile
	// Same players as above, because every pat needs a lookup if the list is enabled
	uuids map[uuid]struct{}
}

func loadPlayerList(directory string) (*playerList, error) {
	list := &playerList{file: filepath.Join(directory, playerListFilename)}
	return list, list.reload()
}

func (l *playerList) reload() error {
	content, err := os.ReadFile(l.file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var players []profile
	for number, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		id, ok := parseUUID(fields[0])
		if !ok {
			logWarn("Skipping line %d in %s: '%s' is not a UUID", number+1, l.file, fields[0])
			continue
		}
		name := "?"
		if len(fields) > 1 {
			name = strings.Join(fields[1:], " ")
		}
		players, _ = withPlayer(players, profile{id, name})
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.set(players)
	return nil
}

// withPlayer returns a copy of the list with the player, and false if nothing changed.
func withPlayer(players []profile, player profile) ([]profile, bool) {
	players = slices.Clone(players)
	for i := range players {
		if players[i].uuid == player.uuid {
			changed := players[i].name != player.name
			players[i] = player
			return players, changed
		}
	}
	return append(players, player), true
}

func (l *playerList) set(players []profile) {
	l.players = players
	l.uuids = make(map[uuid]struct{}, len(players))
	for _, player := range players {
		l.uuids[player.uuid] = struct{}{}
	}
}

func (l *playerList) contains(id uuid) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.uuids[id]
	return ok
}

// add returns false if the player was already in the list with the same nickname.
func (l *playerList) add(player profile) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	players, changed := withPlayer(l.players, player)
	if !changed {
		return false, nil
	}
	return true, l.save(players)
}

// remove returns false if there is no player with the nickname or UUID.
func (l *playerList) remove(nameOrUUID string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	players := slices.DeleteFunc(slices.Clone(l.players), func(player profile) bool { return player.matches(nameOrUUID) })
	if len(players) == len(l.players) {
		return false, nil
	}
	return true, l.save(players)
}

func (l *playerList) names() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	names := make([]string, len(l.players))
	for i, player := range l.players {
		names[i] = player.name
	}
	return names
}

func (l *playerList) save(players []profile) error {
	var content strings.Builder
	for _, player := range players {
		content.WriteString(player.uuid.String() + " " + player.name + "\n")
	}
	if err := writeAtomically(l.file, content.String()); err != nil {
		return err
	}
	l.set(players)
	return nil
}
