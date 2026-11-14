package config

import (
	"cmp"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

type Config struct {
	Discord  DiscordConfig  `yaml:"discord"`
	Postgres PostgresConfig `yaml:"postgres"`
	Topgg    TopggConfig    `yaml:"topgg"`
	Botlist  BotlistConfig  `yaml:"botlist"`
}

type DiscordConfig struct {
	Token         string `yaml:"token"`
	ApplicationID string `yaml:"application_id"`
}

type PostgresConfig struct {
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	Database string `yaml:"database"`
	SSLMode  string `yaml:"ssl_mode"`
}

// ConnString returns the postgres:// connection URL. The username and password
// are escaped, so they may contain any character. An empty port means 5432.
func (c PostgresConfig) ConnString() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.Username, c.Password),
		Host:   net.JoinHostPort(c.Host, cmp.Or(c.Port, "5432")),
		Path:   "/" + c.Database,
	}
	if c.SSLMode != "" {
		u.RawQuery = url.Values{"sslmode": {c.SSLMode}}.Encode()
	}
	return u.String()
}

// validateDatabaseConfig reports the first required database field that is
// missing.
func (c *Config) validateDatabaseConfig() error {
	required := []struct{ name, value string }{
		{"postgres.host", c.Postgres.Host},
		{"postgres.username", c.Postgres.Username},
		{"postgres.database", c.Postgres.Database},
	}
	for _, f := range required {
		if f.value == "" {
			return fmt.Errorf("config: %s is required", f.name)
		}
	}
	return nil
}

type TopggConfig struct {
	Token string `yaml:"token"`
}

type BotlistConfig struct {
	Token string `yaml:"token"`
}

func ReadConfig() (*Config, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	path := filepath.Join(workingDir, "config.yaml")

	var config Config
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, err
	}

	fileData, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	err = yaml.Unmarshal(fileData, &config)
	if err != nil {
		return nil, err
	}
	if err := config.validateDatabaseConfig(); err != nil {
		return nil, err
	}

	return &config, nil
}
