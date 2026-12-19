package config

import (
	"net/url"
	"strings"
	"testing"
)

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
