package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	configFilename = "config.json"
	defaultPort    = 25580
)

// config is the content of config.json. It's never changed after it was loaded, commands replace it with a copy.
type config struct {
	// Address to listen on, "0.0.0.0" means every network interface.
	Host string `json:"host"`
	Port int    `json:"port"`
	// Check with Mojang that players really own the account they connect with.
	OnlineMode bool `json:"onlineMode"`
	// Password which players have to enter in the mod, empty for no password.
	Password   string          `json:"password"`
	MaxPlayers int             `json:"maxPlayers"`
	Debug      bool            `json:"debug"`
	ListMode   string          `json:"listMode"`
	RateLimit  rateLimitConfig `json:"rateLimit"`
}

type rateLimitConfig struct {
	Enabled        bool     `json:"enabled"`
	TokenLimit     int      `json:"tokenLimit"`
	TokenIncrement int      `json:"tokenIncrement"`
	TokenInterval  interval `json:"tokenInterval"`
}

// Who is allowed to pat, same meaning as in the PatPat plugin.
const (
	listDisabled  = "DISABLED"  // everybody
	listWhitelist = "WHITELIST" // only listed players
	listBlacklist = "BLACKLIST" // everybody except listed players
)

func defaultConfig() config {
	return config{
		Host:       "0.0.0.0",
		Port:       defaultPort,
		OnlineMode: true,
		MaxPlayers: 50,
		ListMode:   listDisabled,
		RateLimit:  rateLimitConfig{TokenLimit: 20, TokenIncrement: 1, TokenInterval: interval{1, "sec"}},
	}
}

// loadConfig reads the config or creates it with a random password if it doesn't exist.
func loadConfig(directory string) (*config, error) {
	file := filepath.Join(directory, configFilename)
	loaded := defaultConfig()
	content, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		password := make([]byte, 12)
		rand.Read(password)
		loaded.Password = base64.RawURLEncoding.EncodeToString(password)
		return &loaded, loaded.save(directory)
	}
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(content))) == 0 {
		return nil, fmt.Errorf("%s is empty, fix it or delete it to create a new one", file)
	}
	if err := json.Unmarshal(content, &loaded); err != nil {
		return nil, fmt.Errorf("%s is not valid: %w", file, err)
	}
	if err := loaded.validate(); err != nil {
		return nil, fmt.Errorf("%s is not valid: %w", file, err)
	}
	return &loaded, nil
}

func (c *config) validate() error {
	switch {
	case strings.TrimSpace(c.Host) == "":
		return errors.New("'host' must not be empty")
	case c.Port < 0 || c.Port > 65535:
		return errors.New("'port' must be between 0 and 65535")
	case c.MaxPlayers < 1:
		return errors.New("'maxPlayers' must be at least 1")
	case !isListMode(c.ListMode):
		return errors.New("'listMode' must be DISABLED, WHITELIST or BLACKLIST")
	case c.RateLimit.TokenLimit < 1:
		return errors.New("'rateLimit.tokenLimit' must be at least 1")
	case c.RateLimit.TokenIncrement < 1:
		return errors.New("'rateLimit.tokenIncrement' must be at least 1")
	case c.RateLimit.TokenInterval.value < 1:
		return errors.New("'rateLimit.tokenInterval' must be at least 1sec")
	}
	return nil
}

func isListMode(mode string) bool {
	return mode == listDisabled || mode == listWhitelist || mode == listBlacklist
}

func (c *config) save(directory string) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	var content strings.Builder
	encoder := json.NewEncoder(&content)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(c); err != nil {
		return err
	}
	return writeAtomically(filepath.Join(directory, configFilename), content.String())
}

// writeAtomically never leaves a half written file behind. Only the owner can read it, because of the password.
func writeAtomically(file, content string) error {
	temp := file + ".tmp"
	if err := os.WriteFile(temp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(temp, file)
}

// interval is a time like "1sec", "5s", "2min", "1hour" or "1day", same format as in the PatPat plugin.
type interval struct {
	value int
	unit  string
}

var (
	intervalPattern = regexp.MustCompile(`^(\d{1,9})([a-z]*)$`)
	intervalUnits   = map[string]string{
		"": "sec", "s": "sec", "sec": "sec", "second": "sec", "seconds": "sec",
		"m": "min", "min": "min", "minute": "min", "minutes": "min",
		"h": "hour", "hour": "hour", "hours": "hour",
		"d": "day", "day": "day", "days": "day",
	}
	unitDurations = map[string]time.Duration{"sec": time.Second, "min": time.Minute, "hour": time.Hour, "day": 24 * time.Hour}
)

func parseInterval(text string) (interval, error) {
	match := intervalPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if match == nil {
		return interval{}, fmt.Errorf("'%s' is not a time, use for example: 15, 30s, 20min, 1hour, 2day", text)
	}
	unit, ok := intervalUnits[match[2]]
	if !ok {
		return interval{}, fmt.Errorf("'%s' is not a time unit, use sec, min, hour or day", match[2])
	}
	value, _ := strconv.Atoi(match[1])
	if time.Duration(value) > maxInterval/unitDurations[unit] {
		return interval{}, fmt.Errorf("'%s' is too long", text)
	}
	return interval{value, unit}, nil
}

// maxInterval is about 100 years, longer ones could overflow.
const maxInterval = 100 * 365 * 24 * time.Hour

func (i interval) duration() time.Duration {
	return time.Duration(i.value) * unitDurations[i.unit]
}

func (i interval) String() string {
	return strconv.Itoa(i.value) + i.unit
}

func (i interval) MarshalJSON() ([]byte, error) {
	return json.Marshal(i.String())
}

func (i *interval) UnmarshalJSON(content []byte) error {
	// Also allows a number without quotes
	parsed, err := parseInterval(strings.Trim(string(content), `"`))
	if err == nil {
		*i = parsed
	}
	return err
}
