package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const help = `info                                        version and connected players
pat <player> [<player>|console]             show a pat to everybody
kick <player>                               disconnect a player
list info                                   show the player list
list set (DISABLED | WHITELIST | BLACKLIST) who can pat
list add <nickname | uuid>
list remove <nickname | uuid>
ratelimit info [<player>]
ratelimit (enable | disable)
ratelimit set (limit | increment) <number>
ratelimit set interval <time>               for example 1sec, 5min, 1hour
reload                                      read config.json and player-list.txt again
stop`

// commands of the console, they work like /patpat of the PatPat plugin.
type commands struct {
	gateway *gateway
	print   func(text string)
}

func (c *commands) printf(format string, args ...any) {
	c.print(fmt.Sprintf(format, args...))
}

func (c *commands) execute(line string) {
	args := arguments(strings.Fields(line))
	if len(args) == 0 {
		return
	}
	if first := strings.ToLower(args[0]); first == "/patpat" || first == "patpat" {
		args = args[1:]
	}
	if err := c.run(args); err != nil {
		c.print(err.Error())
	}
}

func (c *commands) run(args arguments) error {
	switch args.nextKeyword("help") {
	case "help", "?":
		c.print(help)
		return nil
	case "info":
		c.info()
		return nil
	case "pat":
		return c.pat(args)
	case "kick":
		return c.kick(args)
	case "list":
		return c.list(args)
	case "ratelimit":
		return c.rateLimit(args)
	case "reload":
		if err := c.gateway.reload(); err != nil {
			return err
		}
		c.print("Reloaded. Changes of 'host' and 'port' need a restart.")
		return nil
	default:
		return errors.New("Unknown command, use 'help'")
	}
}

func (c *commands) info() {
	players := c.gateway.onlinePlayers()
	names := make([]string, len(players))
	for i, player := range players {
		names[i] = player.name
	}
	c.printf("Version: %s", version)
	c.printf("Online (%d/%d): %s", len(players), c.gateway.config().MaxPlayers, strings.Join(names, ", "))
}

func (c *commands) pat(args arguments) error {
	patted, err := c.onlinePlayer(args.next())
	if err != nil {
		return usageOr(err, "pat <player> [<player>|console]")
	}
	var who *profile
	if name := args.next(); name != "" && !strings.EqualFold(name, "console") {
		if who, err = c.onlinePlayer(name); err != nil {
			return err
		}
	}
	c.gateway.patFromConsole(*patted, who)
	c.printf("Patted %s", patted.name)
	return nil
}

func (c *commands) kick(args arguments) error {
	player, err := c.onlinePlayer(args.next())
	if err != nil {
		return usageOr(err, "kick <player>")
	}
	c.gateway.kick(player.uuid)
	c.printf("Kicked %s. Use 'list set BLACKLIST' and 'list add %[1]s' to ignore their pats or change the password to lock them out.", player.name)
	return nil
}

func (c *commands) list(args arguments) error {
	list := c.gateway.playerList
	switch args.nextKeyword("info") {
	case "info":
		names := list.names()
		c.printf("Mode: %s", c.gateway.config().ListMode)
		c.printf("Players (%d): %s", len(names), strings.Join(names, ", "))
	case "set":
		mode := strings.ToUpper(args.next())
		if !isListMode(mode) {
			return errors.New("Usage: list set (DISABLED | WHITELIST | BLACKLIST)")
		}
		if err := c.gateway.changeConfig(func(config *config) { config.ListMode = mode }); err != nil {
			return err
		}
		c.printf("List mode is now %s", mode)
	case "add":
		player, err := c.lookupPlayer(args.next())
		if err != nil {
			return usageOr(err, "list add <nickname | uuid>")
		}
		added, err := list.add(*player)
		if err != nil {
			return err
		}
		if !added {
			c.printf("%s is already in the list", player.name)
			return nil
		}
		c.printf("Added %s (%s)", player.name, player.uuid)
	case "remove":
		player := args.next()
		if player == "" {
			return usageOr(errMissing, "list remove <nickname | uuid>")
		}
		removed, err := list.remove(player)
		if err != nil {
			return err
		}
		if !removed {
			c.printf("%s is not in the list", player)
			return nil
		}
		c.printf("Removed %s", player)
	default:
		return errors.New("Usage: list (info | set | add | remove)")
	}
	return nil
}

func (c *commands) rateLimit(args arguments) error {
	switch args.nextKeyword("info") {
	case "info":
		if name := args.next(); name != "" {
			player, err := c.onlinePlayer(name)
			if err != nil {
				return err
			}
			c.printf("%s has %d pats left", player.name, c.gateway.rateLimiter.availablePats(player.uuid))
			return nil
		}
		limit := c.gateway.config().RateLimit
		state := "disabled"
		if limit.Enabled {
			state = "enabled"
		}
		c.printf("Rate limit: %s", state)
		c.printf("Limit: %d, increment: %d every %s", limit.TokenLimit, limit.TokenIncrement, limit.TokenInterval)
		return nil
	case "enable":
		return c.changeRateLimit("Rate limit is now enabled", func(limit *rateLimitConfig) { limit.Enabled = true })
	case "disable":
		return c.changeRateLimit("Rate limit is now disabled", func(limit *rateLimitConfig) { limit.Enabled = false })
	case "set":
		return c.setRateLimit(args.nextKeyword(""), args.next())
	default:
		return errors.New("Usage: ratelimit (info | enable | disable | set)")
	}
}

func (c *commands) setRateLimit(option, value string) error {
	if value == "" || option != "limit" && option != "increment" && option != "interval" {
		return errors.New("Usage: ratelimit set (limit | increment | interval) <value>")
	}
	if option == "interval" {
		parsed, err := parseInterval(value)
		if err != nil {
			return err
		}
		if parsed.value < 1 {
			return errors.New("Interval must be at least 1sec")
		}
		return c.changeRateLimit("Interval is now "+parsed.String(), func(limit *rateLimitConfig) { limit.TokenInterval = parsed })
	}

	number, err := strconv.ParseInt(value, 10, 32)
	if err != nil || number < 1 {
		return fmt.Errorf("'%s' is not a number greater than 0", value)
	}
	if option == "limit" {
		return c.changeRateLimit("Limit is now "+value, func(limit *rateLimitConfig) { limit.TokenLimit = int(number) })
	}
	return c.changeRateLimit("Increment is now "+value, func(limit *rateLimitConfig) { limit.TokenIncrement = int(number) })
}

func (c *commands) changeRateLimit(message string, change func(*rateLimitConfig)) error {
	if err := c.gateway.changeConfig(func(config *config) { change(&config.RateLimit) }); err != nil {
		return err
	}
	c.print(message)
	return nil
}

func (c *commands) onlinePlayer(nameOrUUID string) (*profile, error) {
	if nameOrUUID == "" {
		return nil, errMissing
	}
	for _, player := range c.gateway.onlinePlayers() {
		if player.matches(nameOrUUID) {
			return &player, nil
		}
	}
	return nil, fmt.Errorf("%s is not connected", nameOrUUID)
}

// lookupPlayer finds also players who aren't connected.
func (c *commands) lookupPlayer(nameOrUUID string) (*profile, error) {
	player, err := c.onlinePlayer(nameOrUUID)
	if err == nil || errors.Is(err, errMissing) {
		return player, err
	}
	if id, ok := parseUUID(nameOrUUID); ok {
		return &profile{id, "?"}, nil
	}
	player, err = c.gateway.mojang.findPlayer(nameOrUUID)
	if err != nil {
		return nil, fmt.Errorf("Failed to look up %s (%w), try again or use the UUID", nameOrUUID, err)
	}
	if player == nil {
		return nil, fmt.Errorf("There is no Minecraft account with the name %s", nameOrUUID)
	}
	return player, nil
}

var errMissing = errors.New("an argument is missing")

func usageOr(err error, usage string) error {
	if errors.Is(err, errMissing) {
		return errors.New("Usage: " + usage)
	}
	return err
}

type arguments []string

// next returns an empty string if there are no more arguments.
func (a *arguments) next() string {
	if len(*a) == 0 {
		return ""
	}
	first := (*a)[0]
	*a = (*a)[1:]
	return first
}

func (a *arguments) nextKeyword(defaultValue string) string {
	if next := a.next(); next != "" {
		return strings.ToLower(next)
	}
	return defaultValue
}
