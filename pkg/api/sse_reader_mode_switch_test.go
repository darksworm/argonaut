package api

import (
	"io"
	"strings"
	"testing"
)

func TestReadLine_SwitchToDirectReading_KeepsBytesTheReaderBuffered(t *testing.T) {
	big := strings.Repeat("a", 30)
	stream := "data:b\n\ndata:c\n\ndata: " + big + "\n\ndata:d\n\n"
	config := &SSEConfig{InitialBuffer: 8, MaxBuffer: 64, MaxAccumulated: 1024, GrowthStrategy: "adaptive",
		SmallGrowth: 8, MediumGrowth: 8, LargeGrowth: 8, XLargeGrowth: 8}
	reader := NewAccumulatingSSEReader(io.NopCloser(strings.NewReader(stream)), config)
	defer reader.Close()

	var got []string
	for {
		line, err := reader.ReadLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("unexpected error after %v: %v", got, err)
		}
		got = append(got, line)
	}

	want := []string{"b", "c", big, "d"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestReadEvent_UnterminatedLastEvent_ReturnedWithoutError(t *testing.T) {
	reader := NewAccumulatingSSEReader(io.NopCloser(strings.NewReader("data: x")), nil)
	defer reader.Close()

	event, err := reader.ReadEvent()

	if err != nil || string(event) != "data: x" {
		t.Errorf("ReadEvent = %q, %v; want the partial event and no error", event, err)
	}
}
