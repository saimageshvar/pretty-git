package main

import (
	"context"
	"fmt"
	"os"

	"github.com/charmbracelet/lipgloss"

	ui "github.com/sai/pretty-git/internal/ui"
	"github.com/sai/pretty-git/internal/update"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage())
		os.Exit(1)
	}

	switch os.Args[1] {
	case "-h", "--help", "help":
		fmt.Fprint(os.Stdout, usage())
		return
	case "-v", "--version", "version":
		printVersion()
		return
	}

	// Per-command help: `pgit <command> -h|--help`.
	switch os.Args[1] {
	case "branch", "checkout", "log", "merge", "list", "bulk-delete", "prompt":
		if wantsHelp(os.Args[2:]) {
			fmt.Fprint(os.Stdout, commandHelp(os.Args[1]))
			return
		}
	}

	runWithUpdate := func(command string, run func()) {
		update.MaybeNotifyAndUpdate(context.Background(), command, version)
		run()
	}

	switch os.Args[1] {
	case "branch":
		runWithUpdate("branch", runBranch)
	case "checkout":
		runWithUpdate("checkout", func() { runCheckout(os.Args[2:]) })
	case "log":
		runWithUpdate("log", func() { runLog(os.Args[2:]) })
	case "merge":
		runWithUpdate("merge", runMerge)
	case "list":
		runWithUpdate("list", runList)
	case "bulk-delete":
		runWithUpdate("bulk-delete", runBulkDelete)
	case "prompt":
		runWithUpdate("prompt", func() { runPrompt(os.Args[2:]) })
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		fmt.Fprint(os.Stderr, usage())
		os.Exit(1)
	}
}

// usage returns the top-level help text listing every command.
func usage() string {
	return "usage: pgit <command>\n" +
		"  branch                    browse & switch branches\n" +
		"  checkout                  browse & switch branches\n" +
		"  checkout <name>           switch to branch (create if missing)\n" +
		"  checkout -b [name]        create new branch (-p parent, -d description)\n" +
		"  list                      print branch tree (piped to pager)\n" +
		"  bulk-delete               delete merged branches (bulk)\n" +
		"  log [ref]                 browse commit log\n" +
		"  merge                     pick & merge a branch into the current one\n" +
		"  prompt                    print git context for your shell prompt\n" +
		"\n" +
		"  -v, --version             print version information\n" +
		"  -h, --help                show this help\n" +
		"\n" +
		"Run 'pgit <command> --help' for details on a command.\n"
}

// wantsHelp reports whether a -h/--help flag appears in the command's args.
func wantsHelp(args []string) bool {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

// printVersion writes the build version, commit, and date to stdout.
func printVersion() {
	verS := lipgloss.NewStyle().Bold(true).Foreground(ui.ColorAccent).Render(version)
	fmt.Printf("%s %s\n", lipgloss.NewStyle().Bold(true).Render("pgit"), verS)
	fmt.Printf("  %s  %s\n", ui.StyleDim.Render("commit"), commit)
	fmt.Printf("  %s   %s\n", ui.StyleDim.Render("built"), date)
}
