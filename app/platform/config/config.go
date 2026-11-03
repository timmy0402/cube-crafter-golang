package config

import (
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

type Config struct {
	Port     string         `yaml:"port"`
	Discord  DiscordConfig  `yaml:"discord"`
	Postgres PostgresConfig `yaml:"postgres"`
	Topgg    TopggConfig    `yaml:"topgg"`
	Botlist  BotlistConfig  `yaml:"botlist"`
}

type DiscordConfig struct {
	Token         string `yaml:"token"`
	ApplicationID string `yaml:"application_id"`
	PublicKey     string `yaml:"public_key"`
}

type PostgresConfig struct {
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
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

	return &config, nil
}
