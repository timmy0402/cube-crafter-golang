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
