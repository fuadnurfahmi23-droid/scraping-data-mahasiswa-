package main

import (
	"os"

	"mahasiswa-scraper/internal/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:]))
}
