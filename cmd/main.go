package main

import (
	"cubecrafter/app/endpoints"
	platformconfig "cubecrafter/app/platform/config"
	"log"
	"net/http"
)

func main() {
	config, err := platformconfig.ReadConfig()
	if err != nil {
		panic(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /", endpoints.PostAcknowledgement(config.Discord.PublicKey))

	port := config.Port

	log.Fatal(http.ListenAndServe(":"+port, mux))
}
