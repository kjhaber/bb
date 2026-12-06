// Command bb back-burners Claude Code tmux windows: it shelves them into an
// on-disk queue (with Claude's own recap) and restores them later.
package main

import (
	"fmt"
	"os"
)

// version is set at build time via -ldflags "-X main.version=..."
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "bb: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "tui"
	if len(args) > 0 {
		cmd = args[0]
		args = args[1:]
	}
	switch cmd {
	case "tui":
		return cmdTUI(newApp(), args)
	case "shelve":
		return cmdShelve(os.Stdout, newApp(), args)
	case "list", "ls":
		return cmdList(os.Stdout, newApp(), args)
	case "restore":
		return cmdRestore(os.Stdout, newApp(), args)
	case "version", "--version", "-v":
		fmt.Println("bb version", version)
		return nil
	default:
		return fmt.Errorf("unknown command %q (try: tui, shelve, list, restore)", cmd)
	}
}
