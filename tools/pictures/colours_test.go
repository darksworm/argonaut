package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

func TestColoursStayWhenTheSameScreenIsRecordedAgain(t *testing.T) {
	gone, added := mainColoursThatChanged(pictureIn(t, "events.gif"), pictureIn(t, "events-recorded-again.gif"))
	if len(gone)+len(added) > 0 {
		t.Errorf("gone %v, new %v, but only ages and pod names differ", gone, added)
	}
}

func TestColoursShowThatAStatusGotAnotherGreen(t *testing.T) {
	for _, names := range [][2]string{{"apps.png", "apps-other-green.png"}, {"events.gif", "events-other-green.gif"}} {
		gone, added := mainColoursThatChanged(pictureIn(t, names[0]), pictureIn(t, names[1]))
		if len(gone)+len(added) == 0 {
			t.Errorf("%s: no main colour changed", names[0])
		}
	}
}

func TestTheRoundedColoursOfASmallPaletteAreNoNewColours(t *testing.T) {
	ofOneDemoGif := picture{colourShares: map[color.RGBA]float64{{R: 0x60, G: 0x70, B: 0xa1, A: 255}: 0.01}}
	ofItsNextRecording := picture{colourShares: map[color.RGBA]float64{{R: 0x56, G: 0x6d, B: 0x9f, A: 255}: 0.01}}
	if gone, added := mainColoursThatChanged(ofOneDemoGif, ofItsNextRecording); len(gone)+len(added) > 0 {
		t.Errorf("gone %v, new %v", gone, added)
	}
}

func TestSeeThroughPixelsOfAFrameAreNoColour(t *testing.T) {
	frame := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	frame.Set(3, 3, color.White)
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	if got := colourSharesOf([]image.Image{frame}); len(got) != 1 || got[white] != 1 {
		t.Errorf("got %v, want only white", got)
	}
}

func pictureIn(t *testing.T, name string) picture {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodePicture(content)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}
