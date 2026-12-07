package main

import (
	"fmt"
	"io"
	"os"

	"github.com/amlun/agentlens/internal/nativeui"
)

var appVersion = "0.0.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stderr, nativeui.Run))
}

func run(args []string, stderr io.Writer, launch func(string) error) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "agentlens: CLI commands have been retired; start the desktop app without arguments")
		return 2
	}
	if err := launch(appVersion); err != nil {
		fmt.Fprintln(stderr, "agentlens:", err)
		return 1
	}
	return 0
}
