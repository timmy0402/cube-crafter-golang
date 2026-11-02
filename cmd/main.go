package main

import (
	platformconfig "cubecrafter/internal/platform/config"
	"fmt"
)

func main() {
	config, err := platformconfig.ReadConfig()
	if err != nil {
		panic(err)
	}

	fmt.Println(config.Discord)
}
