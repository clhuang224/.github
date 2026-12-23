package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/clhuang224/.github/internal/dependabot"
)

func main() {
	check := flag.Bool("check", false, "report changes without writing files")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "Usage: repo-sync [--check] REPO [REPO ...]")
		os.Exit(2)
	}
	status := 0
	for _, repo := range flag.Args() {
		changed, err := dependabot.Sync(repo, *check)
		switch {
		case err != nil:
			fmt.Fprintf(os.Stderr, "%s: %v\n", repo, err)
			status = 2
		case changed && *check:
			fmt.Println("Needs sync:", repo)
			status = max(status, 1)
		case changed:
			fmt.Println("Updated:", repo)
		}
	}
	os.Exit(status)
}
