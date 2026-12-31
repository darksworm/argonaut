package main

import (
	"errors"
	"fmt"
	"io"
	"os"
)

var errUsage = errors.New("usage: go run ./tools/pictures record <tape>... | keep-real-changes")

func main() {
	if err := run(".", os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, args []string, report io.Writer) error {
	switch {
	case len(args) > 1 && args[0] == "record":
		return recordTapes(root, args[1:])
	case len(args) == 1 && args[0] == "keep-real-changes":
		return keepOnlyRealChanges(root, io.MultiWriter(report, summaryOfTheGitHubRun{}))
	default:
		return errUsage
	}
}

type summaryOfTheGitHubRun struct{}

func (summaryOfTheGitHubRun) Write(text []byte) (int, error) {
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" {
		return len(text), nil
	}
	summary, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer summary.Close()
	return summary.Write(text)
}
