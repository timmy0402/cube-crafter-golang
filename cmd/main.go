package main

import (
	platformconfig "cubecrafter/app/platform/config"
	"log"
)

func main() {
	config, err := platformconfig.ReadConfig()
	if err != nil {
		panic(err)
	}
	_ = config

	// TODO: connect to the Discord gateway (app/adapter/discord/gateway).
	log.Println("config loaded; gateway client not implemented yet")
}
