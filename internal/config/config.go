package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	App       App       `mapstructure:"app"`
	Database  Database  `mapstructure:"database"`
	Downloads Downloads `mapstructure:"downloads"`
	Ytdlp     Ytdlp     `mapstructure:"ytdlp"`
	Worker    Worker    `mapstructure:"worker"`
	Auth      Auth      `mapstructure:"auth"`
}

type App struct {
	Port int `mapstructure:"port"`
}

type Database struct {
	// Driver is "sqlite" or "postgres".
	Driver string `mapstructure:"driver"`
	// DSN is a file path for sqlite or a postgres:// URL.
	DSN string `mapstructure:"dsn"`
}

type Downloads struct {
	Dir string `mapstructure:"dir"`
}

type Ytdlp struct {
	Path string `mapstructure:"path"`
}

type Worker struct {
	MaxConcurrent        int           `mapstructure:"max_concurrent"`
	DefaultCheckInterval time.Duration `mapstructure:"default_check_interval"`
	PollInterval         time.Duration `mapstructure:"poll_interval"`
	MaxAttempts          int           `mapstructure:"max_attempts"`
}

type Auth struct {
	OpenRegistration bool          `mapstructure:"open_registration"`
	SessionTTL       time.Duration `mapstructure:"session_ttl"`
	SessionSecret    string        `mapstructure:"session_secret"`

	// SessionSecretGenerated is true when no secret was configured and a
	// random one was created at startup. Sessions then die on restart.
	SessionSecretGenerated bool `mapstructure:"-"`
}

const defaultSQLiteDSN = "./data/tubarr.db"

// envKeys lists every configuration key that can be overridden with a
// TUBARR_-prefixed environment variable (dots become underscores).
var envKeys = []string{
	"app.port",
	"database.driver",
	"database.dsn",
	"downloads.dir",
	"ytdlp.path",
	"worker.max_concurrent",
	"worker.default_check_interval",
	"worker.poll_interval",
	"worker.max_attempts",
	"auth.open_registration",
	"auth.session_ttl",
	"auth.session_secret",
}

// applyEnv layers TUBARR_-prefixed environment variables over defaults and
// the config file. Viper's AutomaticEnv is not visible to Unmarshal, so
// overrides are applied explicitly with Set, which takes precedence.
func applyEnv(v *viper.Viper) {
	replacer := strings.NewReplacer(".", "_")
	for _, key := range envKeys {
		name := "TUBARR_" + strings.ToUpper(replacer.Replace(key))
		if val, ok := os.LookupEnv(name); ok {
			v.Set(key, val)
		}
	}
}

// Load reads configuration from an optional file, defaults, and
// TUBARR_-prefixed environment variables.
func Load(path string) (*Config, error) {
	v := viper.New()
	setDefaults(v)

	if path != "" {
		v.SetConfigFile(path)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath(".")
		v.AddConfigPath("/config")
		v.AddConfigPath("/etc/tubarr")
	}
	applyEnv(v)

	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok && path != "" {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func setDefaults(v *viper.Viper) {
	// SetDefault (not Set): config file and env overrides must win.
	v.SetDefault("app.port", 8080)
	v.SetDefault("database.driver", "sqlite")
	v.SetDefault("database.dsn", "")
	v.SetDefault("downloads.dir", "./downloads")
	v.SetDefault("ytdlp.path", "yt-dlp")
	v.SetDefault("worker.max_concurrent", 1)
	v.SetDefault("worker.default_check_interval", "6h")
	v.SetDefault("worker.poll_interval", "30s")
	v.SetDefault("worker.max_attempts", 3)
	v.SetDefault("auth.open_registration", false)
	v.SetDefault("auth.session_ttl", "168h")
	v.SetDefault("auth.session_secret", "")
}

func (c *Config) normalize() error {
	if c.App.Port < 1 || c.App.Port > 65535 {
		return fmt.Errorf("app.port %d out of range", c.App.Port)
	}
	switch c.Database.Driver {
	case "sqlite":
		if c.Database.DSN == "" {
			c.Database.DSN = defaultSQLiteDSN
		}
	case "postgres":
		if c.Database.DSN == "" {
			return fmt.Errorf("database.dsn is required for driver postgres")
		}
	default:
		return fmt.Errorf("unknown database.driver %q (want sqlite or postgres)",
			c.Database.Driver)
	}
	if c.Downloads.Dir == "" {
		return fmt.Errorf("downloads.dir must not be empty")
	}
	if c.Worker.MaxConcurrent < 1 {
		return fmt.Errorf("worker.max_concurrent must be >= 1")
	}
	if c.Worker.DefaultCheckInterval <= 0 {
		return fmt.Errorf("worker.default_check_interval must be > 0")
	}
	if c.Worker.PollInterval <= 0 {
		return fmt.Errorf("worker.poll_interval must be > 0")
	}
	if c.Worker.MaxAttempts < 1 {
		c.Worker.MaxAttempts = 3
	}
	if c.Auth.SessionTTL <= 0 {
		return fmt.Errorf("auth.session_ttl must be > 0")
	}
	if c.Auth.SessionSecret == "" {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return fmt.Errorf("generate session secret: %w", err)
		}
		c.Auth.SessionSecret = hex.EncodeToString(secret)
		c.Auth.SessionSecretGenerated = true
	}
	return nil
}
