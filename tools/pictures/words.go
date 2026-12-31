package main

import (
	"regexp"
	"slices"
	"strings"
)

var boxesAndLineEnds = regexp.MustCompile("[─-╿\n]+")

var differsInEachRecording = []struct {
	pattern *regexp.Regexp
	stands  string
}{
	{regexp.MustCompile(`\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2})?Z?`), "<date>"},
	{regexp.MustCompile(`\b((\d+(\.\d+)?(ms|s|m|h|d))+|\d+ (second|minute|hour|day)s? ago)\b`), "<age>"},
	{regexp.MustCompile(`-[4-9bcdf]{8,10}\b(-[a-z0-9]{0,5})?…?`), "-<random>"},
	{regexp.MustCompile(`\b[0-9a-f]{7,40}\b`), "<commit>"},
	{regexp.MustCompile(`\bx\d+ ·`), "x<count> ·"},
	{regexp.MustCompile(`[⠁-⣿]`), "<spinner>"},
}

func wordsOn(screens string) []string {
	var words []string
	for _, text := range boxesAndLineEnds.Split(screens, -1) {
		line := withoutNoise(strings.Join(strings.Fields(text), " "))
		if line != "" && !slices.Contains(words, line) {
			words = append(words, line)
		}
	}
	return words
}

func withoutNoise(line string) string {
	for _, noise := range differsInEachRecording {
		line = noise.pattern.ReplaceAllString(line, noise.stands)
	}
	return line
}
