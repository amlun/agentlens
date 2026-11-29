package main

import (
	"fmt"
	"os"

	"github.com/amlun/agentlens/internal/cli"
	"github.com/amlun/agentlens/internal/nativeui"
)

var appVersion = "0.0.0"

func main() {
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
	}
	if err := nativeui.Run(appVersion); err != nil {
		fmt.Fprintln(os.Stderr, "agentlens:", err)
		os.Exit(1)
	}
}
