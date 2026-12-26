package config

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"

	"cubecrafter/app/platform/secrets"
)

// fakeSecret stands in for Secrets Manager. It records the call it got.
type fakeSecret struct {
	text string
	err  error

	called bool
	key    secrets.Config
	id     string
}

func (f *fakeSecret) fetch(_ context.Context, key secrets.Config, id string) (string, error) {
	f.called, f.key, f.id = true, key, id
	return f.text, f.err
}

// configYAML is a config the bot can start with, whose database is on host.
func configYAML(host string) string {
	return "discord:\n  token: \"bot-token\"\n  application_id: \"123\"\npostgres:\n  host: \"" + host + "\"\n  username: \"bot\"\n  database: \"cubecrafter\"\n"
}

// inDirWithFile moves the test into a new directory whose config.yaml holds
// text, or that has none if text is empty.
func inDirWithFile(t *testing.T, text string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if text == "" {
		return
	}
	if err := os.WriteFile("config.yaml", []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setSecretEnv sets the variables production sets.
func setSecretEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CONFIG_SECRET_ID", "cubecrafter/production")
	t.Setenv("AWS_REGION", "eu-west-2")
	t.Setenv("AWS_ACCESS_KEY_ID", "AKID")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
}

// Without CONFIG_SECRET_ID the file is read, even with AWS keys in the
// environment, as a developer may have.
func TestLoadFromFile(t *testing.T) {
	setSecretEnv(t)
	t.Setenv("CONFIG_SECRET_ID", "")
	inDirWithFile(t, configYAML("from-file"))
	var secret fakeSecret
	var logs bytes.Buffer

	cfg, err := load(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), secret.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Postgres.Host != "from-file" || secret.called {
		t.Errorf("host = %q, Secrets Manager called = %t; want the file's and no call", cfg.Postgres.Host, secret.called)
	}
	if !strings.Contains(logs.String(), "source=config.yaml") {
		t.Errorf("log = %q, want the source named", logs.String())
	}
}

func TestLoadWithoutFile(t *testing.T) {
	t.Setenv("CONFIG_SECRET_ID", "")
	inDirWithFile(t, "")
	var secret fakeSecret
	if _, err := load(t.Context(), slog.New(slog.DiscardHandler), secret.fetch); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}

// With CONFIG_SECRET_ID set the secret is read, and a file beside it ignored.
// The log names the source and holds nothing from the secret.
func TestLoadFromSecret(t *testing.T) {
	setSecretEnv(t)
	inDirWithFile(t, configYAML("from-file"))
	secret := fakeSecret{text: configYAML("from-secret")}
	var logs bytes.Buffer

	cfg, err := load(t.Context(), slog.New(slog.NewTextHandler(&logs, nil)), secret.fetch)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Postgres.Host != "from-secret" || cfg.Discord.Token != "bot-token" {
		t.Errorf("config = %+v, want the secret's", cfg)
	}
	wantKey := secrets.Config{Region: "eu-west-2", AccessKeyID: "AKID", SecretAccessKey: "aws-secret"}
	if secret.id != "cubecrafter/production" || secret.key != wantKey {
		t.Errorf("fetched %q with %+v, want cubecrafter/production with %+v", secret.id, secret.key, wantKey)
	}
	log := logs.String()
	if !strings.Contains(log, `source="secrets manager"`) || !strings.Contains(log, "secret=cubecrafter/production") {
		t.Errorf("log = %q, want the source and the secret's name", log)
	}
	for _, private := range []string{"bot-token", "from-secret", "AKID", "aws-secret"} {
		if strings.Contains(log, private) {
			t.Errorf("log %q holds %q", log, private)
		}
	}
}

// A secret that can't be used stops the start, although a good file is there.
func TestLoadNeverFallsBackToTheFile(t *testing.T) {
	errFetch := errors.New("AccessDeniedException")
	tests := []struct {
		name    string
		secret  fakeSecret
		wantErr string
	}{
		{"not readable", fakeSecret{err: errFetch}, "AccessDeniedException"},
		{"empty", fakeSecret{}, "secret cubecrafter/production"},
		{"not YAML", fakeSecret{text: "discord: [token"}, "secret cubecrafter/production"},
		{"no database host", fakeSecret{text: configYAML("")}, "postgres.host"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setSecretEnv(t)
			inDirWithFile(t, configYAML("from-file"))
			cfg, err := load(t.Context(), slog.New(slog.DiscardHandler), tt.secret.fetch)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("load() = %+v, %v; want an error with %q", cfg, err, tt.wantErr)
			}
		})
	}
}

// A setting only the bot needs is checked in the secret, so that cmd/migrate
// stops a deploy the new bot couldn't start from. In the file it isn't, so
// cmd/migrate runs with only the database filled in.
func TestLoadChecksTheBotsSettingsInTheSecret(t *testing.T) {
	const database = "postgres:\n  host: \"db\"\n  username: \"bot\"\n  database: \"cubecrafter\"\n"
	tests := []struct {
		name    string
		text    string
		wantErr string
	}{
		{"no discord section", database, "discord.token is required"},
		{"discord indentation lost", "discord:\ntoken: \"t\"\napplication_id: \"123\"\n" + database, "discord.token is required"},
		{"no application_id", "discord:\n  token: \"t\"\n" + database, "discord.application_id is required"},
		{"dev_guild_id not an ID", "discord:\n  token: \"t\"\n  application_id: \"123\"\n  dev_guild_id: \"x\"\n" + database, "discord.dev_guild_id"},
		{"s3 filled in partly", configYAML("db") + "s3:\n  region: \"eu-west-2\"\n", "s3.bucket is required"},
		{"scrambler address with no http://", configYAML("db") + "scrambler:\n  base_url: \"scrambler:8080\"\n", "scrambler.base_url"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setSecretEnv(t)
			inDirWithFile(t, tt.text)
			secret := fakeSecret{text: tt.text}
			_, err := load(t.Context(), slog.New(slog.DiscardHandler), secret.fetch)
			if err == nil || !strings.Contains(err.Error(), "secret cubecrafter/production: ") || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("from the secret: err = %v, want the secret named and %q", err, tt.wantErr)
			}

			t.Setenv("CONFIG_SECRET_ID", "")
			if _, err := load(t.Context(), slog.New(slog.DiscardHandler), secret.fetch); err != nil {
				t.Errorf("from the file: err = %v, want nil", err)
			}
		})
	}
}

// The deploy prints these errors in GitHub's log. The YAML library quotes the
// text it stops at, so an error may name the line but never hold the value.
func TestLoadErrorsHideTheSecret(t *testing.T) {
	const value = "hunter2"
	tests := []struct {
		name    string
		text    string
		wantErr string
	}{
		{"unquoted password with a leading star", configYAML("db") + "  password: *" + value + "\n", "line 8"},
		{"token on its section's line", configYAML("db") + "topgg: " + value + "\n", "line 8"},
		{"a key given twice", configYAML("db") + value + ": 1\n" + value + ": 2\n", "line 9"},
		{"a character YAML doesn't allow", configYAML("db") + "# " + value + "\x01\n", "not usable YAML"},
		{"token in application_id", "discord:\n  token: \"t\"\n  application_id: \"" + value + "\"\npostgres:\n  host: \"db\"\n  username: \"bot\"\n  database: \"cubecrafter\"\n", "discord.application_id is not a Discord ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setSecretEnv(t)
			inDirWithFile(t, "")
			secret := fakeSecret{text: tt.text}
			_, err := load(t.Context(), slog.New(slog.DiscardHandler), secret.fetch)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want one with %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), value) {
				t.Errorf("err = %q holds the value %q", err, value)
			}
		})
	}
}

func TestLoadNamesTheMissingVariable(t *testing.T) {
	for _, name := range []string{"AWS_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		t.Run(name, func(t *testing.T) {
			setSecretEnv(t)
			t.Setenv(name, "")
			inDirWithFile(t, configYAML("from-file"))
			var secret fakeSecret
			_, err := load(t.Context(), slog.New(slog.DiscardHandler), secret.fetch)
			if err == nil || !strings.Contains(err.Error(), name+" is required") || secret.called {
				t.Errorf("err = %v, Secrets Manager called = %t; want %s named and no call", err, secret.called, name)
			}
		})
	}
}

func TestPostgresConnString(t *testing.T) {
	tests := []struct {
		name        string
		cfg         PostgresConfig
		wantHost    string
		wantSSLMode string
	}{
		{
			name:        "all fields",
			cfg:         PostgresConfig{Host: "db.example.com", Port: "6432", Username: "bot", Password: "p@ss/w:rd?#%", Database: "cubecrafter", SSLMode: "require"},
			wantHost:    "db.example.com:6432",
			wantSSLMode: "require",
		},
		{
			name:     "default port and no sslmode",
			cfg:      PostgresConfig{Host: "localhost", Username: "bot", Password: "secret", Database: "cubecrafter"},
			wantHost: "localhost:5432",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.cfg.ConnString()
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("ConnString() = %q, not a URL: %v", got, err)
			}
			pass, _ := u.User.Password()
			if u.Scheme != "postgres" || u.Host != tt.wantHost || u.Path != "/"+tt.cfg.Database ||
				u.User.Username() != tt.cfg.Username || pass != tt.cfg.Password {
				t.Errorf("ConnString() = %q, parsed back to scheme %q host %q path %q user %q password %q",
					got, u.Scheme, u.Host, u.Path, u.User.Username(), pass)
			}
			if sslmode := u.Query().Get("sslmode"); sslmode != tt.wantSSLMode {
				t.Errorf("sslmode = %q, want %q", sslmode, tt.wantSSLMode)
			}
			if tt.wantSSLMode == "" && u.RawQuery != "" {
				t.Errorf("ConnString() = %q, want no query", got)
			}
		})
	}
}

func TestDiscordIDs(t *testing.T) {
	tests := []struct {
		name      string
		cfg       DiscordConfig
		wantApp   int64
		wantGuild int64
		appErr    bool
		guildErr  bool
	}{
		{"both set", DiscordConfig{ApplicationID: "1197268536918278236", DevGuildID: "123"}, 1197268536918278236, 123, false, false},
		{"no dev guild means global", DiscordConfig{ApplicationID: "1"}, 1, 0, false, false},
		{"application_id missing", DiscordConfig{}, 0, 0, true, false},
		{"application_id not a number", DiscordConfig{ApplicationID: "abc", DevGuildID: "12x"}, 0, 0, true, true},
		{"negative ids", DiscordConfig{ApplicationID: "-1", DevGuildID: "-2"}, 0, 0, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, err := tt.cfg.AppID()
			if (err != nil) != tt.appErr || app != tt.wantApp {
				t.Errorf("AppID() = %d, %v; want %d, error %t", app, err, tt.wantApp, tt.appErr)
			}
			if err != nil && !strings.Contains(err.Error(), "discord.application_id") {
				t.Errorf("AppID() error %q doesn't name the key", err)
			}
			guild, err := tt.cfg.DevGuild()
			if (err != nil) != tt.guildErr || guild != tt.wantGuild {
				t.Errorf("DevGuild() = %d, %v; want %d, error %t", guild, err, tt.wantGuild, tt.guildErr)
			}
			if err != nil && !strings.Contains(err.Error(), "discord.dev_guild_id") {
				t.Errorf("DevGuild() error %q doesn't name the key", err)
			}
		})
	}
}

func TestValidateDatabaseConfig(t *testing.T) {
	valid := Config{Postgres: PostgresConfig{Host: "localhost", Username: "bot", Database: "cubecrafter"}}
	if err := valid.validateDatabaseConfig(); err != nil {
		t.Fatalf("validateDatabaseConfig() = %v, want nil", err)
	}

	tests := []struct {
		field  string
		modify func(*Config)
	}{
		{"postgres.host", func(c *Config) { c.Postgres.Host = "" }},
		{"postgres.username", func(c *Config) { c.Postgres.Username = "" }},
		{"postgres.database", func(c *Config) { c.Postgres.Database = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			c := valid
			tt.modify(&c)
			err := c.validateDatabaseConfig()
			if err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Fatalf("validateDatabaseConfig() = %v, want an error naming %s", err, tt.field)
			}
		})
	}
}

func TestScramblerURL(t *testing.T) {
	valid := map[string]string{
		"":                         "https://api.cubecrafter.app",
		"http://api-host:8080":     "http://api-host:8080",
		"https://api.example.org/": "https://api.example.org/",
	}
	for baseURL, want := range valid {
		u, err := ScramblerConfig{BaseURL: baseURL}.URL()
		if err != nil || u.String() != want {
			t.Errorf("URL() for %q = %v, %v; want %s", baseURL, u, err, want)
		}
	}
	for _, baseURL := range []string{
		"api-host:8080", "api-host", "//api-host", "ftp://api-host", "http://", "http://api-host:port",
		"https://api.example.org/v1", "https://api.example.org?key=1", "https://user:hunter2@api.example.org",
	} {
		u, err := ScramblerConfig{BaseURL: baseURL}.URL()
		if err == nil || !strings.Contains(err.Error(), "scrambler.base_url") {
			t.Errorf("URL() for %q = %v, %v; want an error naming scrambler.base_url", baseURL, u, err)
			continue
		}
		// The deploy prints config errors in a public log.
		if strings.Contains(err.Error(), baseURL) {
			t.Errorf("error %q holds the value %q", err, baseURL)
		}
	}
}

func TestS3Enabled(t *testing.T) {
	full := S3Config{Region: "eu-west-2", Bucket: "pictures", AccessKeyID: "AKID", SecretAccessKey: "secret"}
	if on, err := full.Enabled(); !on || err != nil {
		t.Errorf("full section: Enabled() = %v, %v; want true, nil", on, err)
	}
	withEndpoint := full
	withEndpoint.Endpoint = "https://storage.example.com"
	if on, err := withEndpoint.Enabled(); !on || err != nil {
		t.Errorf("full section with an endpoint: Enabled() = %v, %v; want true, nil", on, err)
	}
	if on, err := (S3Config{}).Enabled(); on || err != nil {
		t.Errorf("empty section: Enabled() = %v, %v; want false, nil", on, err)
	}

	tests := []struct {
		field  string
		modify func(*S3Config)
	}{
		{"s3.region", func(c *S3Config) { c.Region = "" }},
		{"s3.bucket", func(c *S3Config) { c.Bucket = "" }},
		{"s3.access_key_id", func(c *S3Config) { c.AccessKeyID = "" }},
		{"s3.secret_access_key", func(c *S3Config) { c.SecretAccessKey = "" }},
		// An endpoint alone is a section that was started, not an empty one.
		{"s3.region", func(c *S3Config) { *c = S3Config{Endpoint: "https://storage.example.com"} }},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			c := full
			tt.modify(&c)
			on, err := c.Enabled()
			if on || err == nil || !strings.Contains(err.Error(), tt.field) {
				t.Errorf("Enabled() = %v, %v; want an error naming %s", on, err, tt.field)
			}
		})
	}
}

func TestAzureSQLConnString(t *testing.T) {
	cfg := AzureSQLConfig{Host: "cube.database.windows.net", Username: "bot", Password: "p@ss/w:rd?#%&", Database: "cube crafter"}
	got, err := cfg.ConnString()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("ConnString() = %q, not a URL: %v", got, err)
	}
	pass, _ := u.User.Password()
	q := u.Query()
	if u.Scheme != "sqlserver" || u.Host != "cube.database.windows.net:1433" ||
		u.User.Username() != "bot" || pass != cfg.Password ||
		q.Get("database") != "cube crafter" || q.Get("encrypt") != "true" {
		t.Errorf("ConnString() = %q, parsed back to scheme %q host %q user %q password %q query %v",
			got, u.Scheme, u.Host, u.User.Username(), pass, q)
	}
	if q.Has("TrustServerCertificate") {
		t.Errorf("ConnString() = %q, want the certificate checked by default", got)
	}

	local := cfg
	local.TrustServerCertificate = true
	got, err = local.ConnString()
	if err != nil {
		t.Fatal(err)
	}
	u, err = url.Parse(got)
	if err != nil {
		t.Fatalf("ConnString() = %q, not a URL: %v", got, err)
	}
	if q := u.Query(); q.Get("TrustServerCertificate") != "true" || q.Get("encrypt") != "true" {
		t.Errorf("ConnString() with TrustServerCertificate = %q, want the certificate trusted and the connection still encrypted", got)
	}

	for _, missing := range []string{"host", "username", "database"} {
		c := cfg
		switch missing {
		case "host":
			c.Host = ""
		case "username":
			c.Username = ""
		case "database":
			c.Database = ""
		}
		if _, err := c.ConnString(); err == nil || !strings.Contains(err.Error(), "azure_sql."+missing) {
			t.Errorf("ConnString() without %s: err = %v, want it named", missing, err)
		}
	}
}
