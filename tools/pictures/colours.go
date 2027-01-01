package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	_ "image/png"
	"slices"
)

const (
	mainColourMinShare   = 0.001
	presentColourShare   = 0.0001
	nearColourMaxChannel = 16
)

type picture struct {
	size         image.Point
	colourShares map[color.RGBA]float64
}

func decodePicture(content []byte) (picture, error) {
	frames, err := decodeFrames(content)
	if err != nil {
		return picture{}, err
	}
	return picture{size: frames[0].Bounds().Size(), colourShares: colourSharesOf(frames)}, nil
}

func decodeFrames(content []byte) ([]image.Image, error) {
	_, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	if format != "gif" {
		still, _, err := image.Decode(bytes.NewReader(content))
		return []image.Image{still}, err
	}
	animation, err := gif.DecodeAll(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	frames := make([]image.Image, len(animation.Image))
	for i, frame := range animation.Image {
		frames[i] = frame
	}
	return frames, nil
}

func colourSharesOf(frames []image.Image) map[color.RGBA]float64 {
	counts := map[color.RGBA]int{}
	drawn := 0
	for _, frame := range frames {
		drawn += countColours(frame, counts)
	}
	shares := make(map[color.RGBA]float64, len(counts))
	for colour, count := range counts {
		shares[colour] = float64(count) / float64(drawn)
	}
	return shares
}

func countColours(frame image.Image, counts map[color.RGBA]int) int {
	area := frame.Bounds()
	drawn := 0
	for pixel := range area.Dx() * area.Dy() {
		x, y := area.Min.X+pixel%area.Dx(), area.Min.Y+pixel/area.Dx()
		colour := color.RGBAModel.Convert(frame.At(x, y)).(color.RGBA)
		if colour.A > 0 {
			counts[colour]++
			drawn++
		}
	}
	return drawn
}

func mainColoursThatChanged(before, after picture) (gone, added []string) {
	return mainColoursMissingIn(after, before), mainColoursMissingIn(before, after)
}

func mainColoursMissingIn(other, shown picture) []string {
	var missing []string
	for colour, share := range shown.colourShares {
		if share >= mainColourMinShare && !other.hasColourNear(colour) {
			missing = append(missing, fmt.Sprintf("#%02x%02x%02x", colour.R, colour.G, colour.B))
		}
	}
	slices.Sort(missing)
	return missing
}

func (p picture) hasColourNear(wanted color.RGBA) bool {
	for colour, share := range p.colourShares {
		if share >= presentColourShare && isNear(colour, wanted) {
			return true
		}
	}
	return false
}

func isNear(a, b color.RGBA) bool {
	return channelDistance(a.R, b.R) <= nearColourMaxChannel &&
		channelDistance(a.G, b.G) <= nearColourMaxChannel &&
		channelDistance(a.B, b.B) <= nearColourMaxChannel
}

func channelDistance(a, b uint8) uint8 {
	return max(a, b) - min(a, b)
}
