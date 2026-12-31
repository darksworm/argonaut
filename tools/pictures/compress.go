package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

const (
	coloursOfManyThemes = 256
	coloursOfOneTheme   = 96
)

var gifInAssets = regexp.MustCompile(`(?m)^Output (assets/argonaut_(\w+)\.gif)$`)

func compressGifOf(root, tape string) error {
	content, err := os.ReadFile(filepath.Join(root, tape))
	if err != nil {
		return err
	}
	output := gifInAssets.FindSubmatch(content)
	if output == nil {
		return nil
	}
	return compressGif(root, string(output[1]), coloursFor(string(output[2])))
}

func coloursFor(picture string) int {
	if picture == "events" {
		return coloursOfOneTheme
	}
	return coloursOfManyThemes
}

func compressGif(root, gif string, colours int) error {
	onePaletteForAllFrames := fmt.Sprintf(
		"fps=8,scale=1080:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=%d[p];[b][p]paletteuse=dither=bayer:bayer_scale=3", colours)
	small := gif + ".small.gif"
	if _, err := runVisibly(root, "ffmpeg", "-v", "error", "-y", "-i", gif, "-vf", onePaletteForAllFrames, small); err != nil {
		return fmt.Errorf("compress %s: %w", gif, err)
	}
	return os.Rename(filepath.Join(root, small), filepath.Join(root, gif))
}
