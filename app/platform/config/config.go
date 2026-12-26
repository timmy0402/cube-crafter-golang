// Package config reads the settings of the bot and its tools: from config.yaml
// in development, and from AWS Secrets Manager in production (Load).
package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"

	"cubecrafter/app/platform/secrets"
)

type Config struct {
	Discord   DiscordConfig   `yaml:"discord"`
	Postgres  PostgresConfig  `yaml:"postgres"`
	AzureSQL  AzureSQLConfig  `yaml:"azure_sql"`
	Scrambler ScramblerConfig `yaml:"scrambler"`
	S3        S3Config        `yaml:"s3"`
	Topgg     TopggConfig     `yaml:"topgg"`
	Botlist   BotlistConfig   `yaml:"botlist"`
}

type DiscordConfig struct {
	Token         string `yaml:"token"`
	ApplicationID string `yaml:"application_id"`
	// DevGuildID is the test server to register commands in. Empty registers
	// them globally, which production does.
	DevGuildID string `yaml:"dev_guild_id"`
}

// AppID returns application_id, which the bot needs and the database tools
// don't.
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

// parseSnowflake leaves the value out of its error: a token pasted into the
// wrong field would be shown.
func parseSnowflake(field, value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("config: %s is not a Discord ID", field)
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

// validateBotConfig reports the first setting that would stop the bot at its
// start: a missing token, an ID or a Scrambler address that isn't one, or an s3
// section filled in only partly.
func (c *Config) validateBotConfig() error {
	if c.Discord.Token == "" {
		return errors.New("config: discord.token is required")
	}
	if _, err := c.Discord.AppID(); err != nil {
		return err
	}
	if _, err := c.Discord.DevGuild(); err != nil {
		return err
	}
	if _, err := c.Scrambler.URL(); err != nil {
		return err
	}
	_, err := c.S3.Enabled()
	return err
}

// defaultScramblerURL is the Scrambler's public address.
const defaultScramblerURL = "https://api.cubecrafter.app"

// ScramblerConfig is where the bot gets its scrambles.
type ScramblerConfig struct {
	// BaseURL is the Scrambler's address. Empty means the public one, which
	// limits how many requests a client may send. A bot that shares a network
	// with the Scrambler can call it directly instead, without the limits.
	BaseURL string `yaml:"base_url"`
}

// URL returns the Scrambler's address. It fails unless base_url is empty or an
// http or https address of a host alone: the Scrambler's links to its pictures
// start at the root, so a path would be lost.
func (c ScramblerConfig) URL() (*url.URL, error) {
	u, err := url.Parse(cmp.Or(c.BaseURL, defaultScramblerURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(`config: scrambler.base_url is not an address like "https://api.example.com"`)
	}
	return u, nil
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
// otherwise turn the pictures off without a word. With config.yaml only the bot
// calls it, so cmd/migrate runs whatever the section holds.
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

// secretIDEnv is the environment variable that switches Load to Secrets
// Manager. It holds the name or the ARN of the secret.
const secretIDEnv = "CONFIG_SECRET_ID"

// secretTimeout bounds the call to Secrets Manager.
const secretTimeout = 10 * time.Second

// Load returns the settings. With CONFIG_SECRET_ID set, as in production, they
// come from that secret in AWS Secrets Manager, which holds the same YAML as
// config.yaml, read with AWS_REGION, AWS_ACCESS_KEY_ID and
// AWS_SECRET_ACCESS_KEY. Otherwise they come from config.yaml (ReadConfig).
//
// A secret that can't be read is an error, never a reason to read the file: a
// file left behind could start the bot with old settings.
//
// The secret must hold everything the bot needs, whichever command reads it.
// The deploy runs cmd/migrate before it stops the running bot, so a mistake in
// the secret fails there, while that bot still answers.
func Load(ctx context.Context, logger *slog.Logger) (*Config, error) {
	return load(ctx, logger, fetchSecret)
}

// load is Load with the call to Secrets Manager as a parameter, for tests.
func load(ctx context.Context, logger *slog.Logger, fetch func(context.Context, secrets.Config, string) (string, error)) (*Config, error) {
	id := os.Getenv(secretIDEnv)
	if id == "" {
		cfg, err := ReadConfig()
		if err != nil {
			return nil, err
		}
		logger.Info("config loaded", "source", "config.yaml")
		return cfg, nil
	}

	var key secrets.Config
	for _, v := range []struct {
		name string
		dst  *string
	}{
		{"AWS_REGION", &key.Region},
		{"AWS_ACCESS_KEY_ID", &key.AccessKeyID},
		{"AWS_SECRET_ACCESS_KEY", &key.SecretAccessKey},
	} {
		if *v.dst = os.Getenv(v.name); *v.dst == "" {
			return nil, fmt.Errorf("config: %s is required when %s is set", v.name, secretIDEnv)
		}
	}
	text, err := fetch(ctx, key, id)
	if err != nil {
		return nil, err
	}
	cfg, err := parse([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("secret %s: %w", id, err)
	}
	if err := cfg.validateBotConfig(); err != nil {
		return nil, fmt.Errorf("secret %s: %w", id, err)
	}
	logger.Info("config loaded", "source", "secrets manager", "secret", id)
	return cfg, nil
}

func fetchSecret(ctx context.Context, key secrets.Config, id string) (string, error) {
	client, err := secrets.NewClient(&http.Client{Timeout: secretTimeout}, key)
	if err != nil {
		return "", err
	}
	return client.GetSecretString(ctx, id)
}

// ReadConfig returns the settings in config.yaml in the working directory.
func ReadConfig() (*Config, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(workingDir, "config.yaml"))
	if err != nil {
		return nil, err
	}
	return parse(data)
}

// parse decodes the YAML in data and checks the database fields, which every
// command needs.
func parse(data []byte) (*Config, error) {
	var config Config
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, hideText(err)
	}
	if err := config.validateDatabaseConfig(); err != nil {
		return nil, err
	}
	return &config, nil
}

// hideText replaces an error of the YAML library with one that only names the
// line. The library quotes the text it stopped at, which can be a password or a
// token, and the deploy prints this error in GitHub's log.
func hideText(err error) error {
	if e, ok := errors.AsType[*yaml.LoadError](err); ok && e.Mark.Line > 0 {
		return fmt.Errorf("config: not usable YAML, line %d", e.Mark.Line)
	}
	return errors.New("config: not usable YAML")
}
