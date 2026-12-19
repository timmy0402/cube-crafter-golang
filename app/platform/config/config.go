package config

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"go.yaml.in/yaml/v4"
)

type Config struct {
	Discord  DiscordConfig  `yaml:"discord"`
	Postgres PostgresConfig `yaml:"postgres"`
	AzureSQL AzureSQLConfig `yaml:"azure_sql"`
	S3       S3Config       `yaml:"s3"`
	Topgg    TopggConfig    `yaml:"topgg"`
	Botlist  BotlistConfig  `yaml:"botlist"`
}

type DiscordConfig struct {
	Token         string `yaml:"token"`
	ApplicationID string `yaml:"application_id"`
	// DevGuildID is the test server to register commands in. Empty registers
	// them globally, which production does.
	DevGuildID string `yaml:"dev_guild_id"`
}

// AppID returns application_id, which the bot needs and cmd/migrate doesn't.
func (c DiscordConfig) AppID() (int64, error) {
	if c.ApplicationID == "" {
		return 0, errors.New("config: discord.application_id is required")
	}
	return parseSnowflake("discord.application_id", c.ApplicationID)
}

// DevGuild returns dev_guild_id, or 0 if it is not set.
func (c DiscordConfig) DevGuild() (int64, error) {
	if c.DevGuildID == "" {
		return 0, nil
	}
	return parseSnowflake("discord.dev_guild_id", c.DevGuildID)
}

func parseSnowflake(field, value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("config: %s %q is not a Discord ID", field, value)
	}
	return id, nil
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

// AzureSQLConfig is the old Azure SQL database, read only by cmd/migratedata
// for the one-time copy into PostgreSQL. The bot never uses it.
type AzureSQLConfig struct {
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	Database string `yaml:"database"`
	// TrustServerCertificate skips the check that the server's certificate is
	// signed by an authority this machine trusts; the connection stays
	// encrypted. Set it only for a local SQL Server container, whose
	// certificate is self-signed. Never for Azure: there the check is what
	// proves the server is Azure before the password is sent.
	TrustServerCertificate bool `yaml:"trust_server_certificate"`
}

// ConnString returns the sqlserver:// URL for go-mssqldb, with an encrypted
// connection that verifies the server's certificate unless
// TrustServerCertificate is set. The username and password are escaped. An
// empty port means 1433. It fails if host, username or database is missing.
func (c AzureSQLConfig) ConnString() (string, error) {
	required := []struct{ name, value string }{
		{"azure_sql.host", c.Host},
		{"azure_sql.username", c.Username},
		{"azure_sql.database", c.Database},
	}
	for _, f := range required {
		if f.value == "" {
			return "", fmt.Errorf("config: %s is required", f.name)
		}
	}
	query := url.Values{"database": {c.Database}, "encrypt": {"true"}}
	if c.TrustServerCertificate {
		query.Set("TrustServerCertificate", "true")
	}
	u := url.URL{
		Scheme:   "sqlserver",
		User:     url.UserPassword(c.Username, c.Password),
		Host:     net.JoinHostPort(c.Host, cmp.Or(c.Port, "1433")),
		RawQuery: query.Encode(),
	}
	return u.String(), nil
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

// S3Config is the bucket the /oll and /pll pictures are read from, at
// startup. An empty section turns the pictures off, and the commands show
// text only.
type S3Config struct {
	Region          string `yaml:"region"`
	Bucket          string `yaml:"bucket"`
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	// Endpoint is the base URL of S3-compatible storage. Empty means AWS S3.
	Endpoint string `yaml:"endpoint"`
}

// Enabled reports whether the section is filled in. It fails when the section
// is only partly filled in, naming the first missing key: such a typo would
// otherwise turn the pictures off without a word. Only the bot calls it, so
// cmd/migrate runs whatever the section holds.
func (c S3Config) Enabled() (bool, error) {
	if c == (S3Config{}) {
		return false, nil
	}
	required := []struct{ name, value string }{
		{"s3.region", c.Region},
		{"s3.bucket", c.Bucket},
		{"s3.access_key_id", c.AccessKeyID},
		{"s3.secret_access_key", c.SecretAccessKey},
	}
	for _, f := range required {
		if f.value == "" {
			return false, fmt.Errorf("config: %s is required when the s3 section is set", f.name)
		}
	}
	return true, nil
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
