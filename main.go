package main

import (
	"embed"
	"os"

	"github.com/QuantumNous/new-api/internal/bootstrap"
	"github.com/QuantumNous/new-api/pkg/updatemaint"
)

//go:embed web/dist
var buildFS embed.FS

//go:embed web/dist/index.html
var indexPage []byte

func main() {
	if updatemaint.HandleCommand(os.Args[1:]) {
		return
	}
	bootstrap.Run(buildFS, indexPage)
}
