package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/imeelinew/pace/internal/cli"
	"github.com/imeelinew/pace/internal/hook"
	"github.com/imeelinew/pace/internal/mcp"
	"github.com/imeelinew/pace/internal/store"
	"github.com/imeelinew/pace/internal/tui"
)

func main() {
	st, err := store.Open("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "pace: %v\n", err)
		os.Exit(1)
	}

	args := os.Args[1:]
	if len(args) == 0 {
		if err := tui.Run(st, strings.TrimSpace(os.Getenv("PACE_SESSION"))); err != nil {
			fmt.Fprintf(os.Stderr, "pace: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if args[0] == "--session" || strings.HasPrefix(args[0], "--session=") {
		sessionID := ""
		if strings.HasPrefix(args[0], "--session=") {
			sessionID = strings.TrimSpace(strings.TrimPrefix(args[0], "--session="))
		} else if len(args) > 1 {
			sessionID = strings.TrimSpace(args[1])
		}
		if err := tui.Run(st, sessionID); err != nil {
			fmt.Fprintf(os.Stderr, "pace: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if args[0] == "mcp" {
		if err := mcp.ServeStdio(st, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "pace mcp: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if args[0] == "hook" {
		if err := hook.Run(st, args[1:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "pace hook: %v\n", err)
			os.Exit(1)
		}
		return
	}

	code := cli.Run(st, args, os.Stdout, os.Stderr)
	os.Exit(code)
}
