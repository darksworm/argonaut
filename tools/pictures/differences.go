package main

import (
	"fmt"
	"slices"
)

const (
	nothingMayDiffer  = 0.0
	liveDataMayDiffer = 0.2
)

type recording struct {
	picture picture
	words   []string
}

func differences(before, after recording, mayDiffer float64) []string {
	return slices.Concat(
		differentSize(before.picture, after.picture),
		differentWords(before.words, after.words, mayDiffer),
		differentColours(before.picture, after.picture),
	)
}

func differentSize(before, after picture) []string {
	if before.size == after.size {
		return nil
	}
	return []string{fmt.Sprintf("size: %dx%d, was %dx%d", after.size.X, after.size.Y, before.size.X, before.size.Y)}
}

func differentWords(before, after []string, mayDiffer float64) []string {
	different, all := countDifferentLines(before, after)
	if float64(different) <= mayDiffer*float64(all) {
		return nil
	}
	return goneAndNew("", missingIn(after, before), missingIn(before, after))
}

func countDifferentLines(before, after []string) (different, all int) {
	gone, added := len(missingIn(after, before)), len(missingIn(before, after))
	return gone + added, len(before) + added
}

func differentColours(before, after picture) []string {
	gone, added := mainColoursThatChanged(before, after)
	return goneAndNew("colour ", gone, added)
}

func goneAndNew(kind string, gone, added []string) []string {
	return append(labelled("gone: "+kind, gone), labelled("new: "+kind, added)...)
}

func missingIn(other, words []string) []string {
	return slices.DeleteFunc(slices.Clone(words), func(line string) bool { return slices.Contains(other, line) })
}

func labelled(label string, lines []string) []string {
	var all []string
	for _, line := range lines {
		all = append(all, label+line)
	}
	return all
}
