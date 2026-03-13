package main

import (
	"log"

	"go-sql-server-gui/internal/ui"
)

func main() {
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}
