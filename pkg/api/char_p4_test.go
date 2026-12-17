package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

// p4Read is one scripted answer of p4Stream.Read: data first, then err once data is used up.
type p4Read struct {
	data string
	err  error
}

// p4Stream answers reads from a script; past the end it returns io.EOF.
// Build it with p4NewStream: Read shortens the script, so it needs its own copy.
type p4Stream struct {
	reads  []p4Read
	closed int
}

func (s *p4Stream) Read(p []byte) (int, error) {
	if len(s.reads) == 0 {
		return 0, io.EOF
	}
	next := s.reads[0]
	n := copy(p, next.data)
	if n < len(next.data) {
		s.reads[0].data = next.data[n:]
		return n, nil
	}
	s.reads = s.reads[1:]
	return n, next.err
}

func p4NewStream(reads []p4Read) *p4Stream {
	return &p4Stream{reads: append([]p4Read(nil), reads...)}
}

func (s *p4Stream) Close() error {
	s.closed++
	return nil
}

var errP4Read = errors.New("p4 read failed")

// p4Config builds a small config so tests reach every limit with a few bytes.
func p4Config(initial, maxBuffer, maxAccumulated int) *SSEConfig {
	return &SSEConfig{
		InitialBuffer:  initial,
		MaxBuffer:      maxBuffer,
		MaxAccumulated: maxAccumulated,
		GrowthStrategy: "adaptive",
		SmallGrowth:    8,
		MediumGrowth:   16,
		LargeGrowth:    32,
		XLargeGrowth:   64,
	}
}

// p4State prints every reader field the read path changes.
func p4State(r *AccumulatingSSEReader) string {
	return fmt.Sprintf("scanner=%t size=%d buf=%d pooled=%t acc=%q accNil=%t metrics=%+v",
		r.useScanner, r.bufferSize, len(r.buffer), r.pooledBuffer != nil,
		r.accumulated, r.accumulated == nil, *r.metrics)
}

// p4Event prints one ReadEvent result, telling a nil event from an empty one.
func p4Event(event []byte, err error) string {
	return fmt.Sprintf("event=%q nil=%t err=%v", event, event == nil, err)
}

type p4ReadCase struct {
	name  string
	cfg   *SSEConfig
	reads []p4Read
	steps int
	want  []string
}

// p4RunReads calls ReadEvent steps times and returns one line per call plus the
// events as they read at the end, which shows whether a later read overwrote one.
func p4RunReads(tc p4ReadCase) []string {
	r := NewAccumulatingSSEReader(p4NewStream(tc.reads), tc.cfg)
	var lines []string
	var kept [][]byte
	for i := 0; i < tc.steps; i++ {
		event, err := r.ReadEvent()
		lines = append(lines, p4Event(event, err), "  "+p4State(r))
		kept = append(kept, event)
	}
	return append(lines, fmt.Sprintf("kept=%q", kept))
}

func p4Compare(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") == strings.Join(want, "\n") {
		return
	}
	var b strings.Builder
	for _, line := range got {
		fmt.Fprintf(&b, "\t\t\t%q,\n", line)
	}
	t.Errorf("transcript differs.\ngot:\n%s\nwant:\n%s", b.String(), strings.Join(want, "\n"))
}

func TestChar_P4_ReadEvent_Transcripts(t *testing.T) {
	for _, tc := range p4ReadCases {
		t.Run(tc.name, func(t *testing.T) {
			p4Compare(t, p4RunReads(tc), tc.want)
		})
	}
}

var p4ReadCases = []p4ReadCase{
	{name: "two events in one read", cfg: p4Config(64, 1024, 4096), steps: 3,
		reads: []p4Read{{data: "data: a\n\ndata: bb\n\n"}},
		want: []string{
			"event=\"data: a\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: bb\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:19 EventsProcessed:1}",
			"event=\"data: bb\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:10 CurrentBuffer:64 AccumulatedBytes:19 EventsProcessed:2}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:10 CurrentBuffer:64 AccumulatedBytes:19 EventsProcessed:2}",
			"kept=[\"data: a\\n\\n\" \"data: bb\\n\\n\" \"\"]",
		}},
	{name: "three events in one read", cfg: p4Config(64, 1024, 4096), steps: 4,
		reads: []p4Read{{data: "data: 1\n\ndata: 2\n\ndata: 3\n\n"}},
		want: []string{
			"event=\"data: 1\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: 2\\n\\ndata: 3\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:27 EventsProcessed:1}",
			"event=\"data: 2\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: 3\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:27 EventsProcessed:2}",
			"event=\"data: 3\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:27 EventsProcessed:3}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:27 EventsProcessed:3}",
			"kept=[\"data: 1\\n\\n\" \"data: 2\\n\\n\" \"data: 3\\n\\n\" \"\"]",
		}},
	{name: "blank events", cfg: p4Config(64, 1024, 4096), steps: 4,
		reads: []p4Read{{data: "\n\ndata: a\n\n\n\ndata: b\n\n"}},
		want: []string{
			"event=\"\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: a\\n\\n\\n\\ndata: b\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:2 CurrentBuffer:64 AccumulatedBytes:22 EventsProcessed:1}",
			"event=\"data: a\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\\n\\ndata: b\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:22 EventsProcessed:2}",
			"event=\"\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: b\\n\\n\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:22 EventsProcessed:3}",
			"event=\"data: b\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:22 EventsProcessed:4}",
			"kept=[\"\\n\\n\" \"data: a\\n\\n\" \"\\n\\n\" \"data: b\\n\\n\"]",
		}},
	{name: "boundary split across reads", cfg: p4Config(64, 1024, 4096), steps: 3,
		reads: []p4Read{{data: "data: a\n"}, {data: "\ndata: b"}, {data: "\n\n"}},
		want: []string{
			"event=\"data: a\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: b\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:16 EventsProcessed:1}",
			"event=\"data: b\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:2}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:2}",
			"kept=[\"data: a\\n\\n\" \"data: b\\n\\n\" \"\"]",
		}},
	{name: "partial event at EOF", cfg: p4Config(64, 1024, 4096), steps: 2,
		reads: []p4Read{{data: "data: tail"}},
		want: []string{
			"event=\"data: tail\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:10 CurrentBuffer:64 AccumulatedBytes:10 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:10 CurrentBuffer:64 AccumulatedBytes:10 EventsProcessed:1}",
			"kept=[\"data: tail\" \"\"]",
		}},
	{name: "EOF with data and a boundary", cfg: p4Config(64, 1024, 4096), steps: 3,
		reads: []p4Read{{data: "data: a\n\ndata: b", err: io.EOF}},
		want: []string{
			"event=\"data: a\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: b\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:16 EventsProcessed:1}",
			"event=\"data: b\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:16 EventsProcessed:2}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:16 EventsProcessed:2}",
			"kept=[\"data: a\\n\\n\" \"data: b\" \"\"]",
		}},
	{name: "EOF with data and no boundary", cfg: p4Config(64, 1024, 4096), steps: 2,
		reads: []p4Read{{data: "data: x", err: io.EOF}},
		want: []string{
			"event=\"data: x\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:1}",
			"kept=[\"data: x\" \"\"]",
		}},
	{name: "read error with data", cfg: p4Config(64, 1024, 4096), steps: 3,
		reads: []p4Read{{data: "data: x", err: errP4Read}},
		want: []string{
			"event=\"\" nil=true err=p4 read failed",
			"  scanner=true size=64 buf=64 pooled=false acc=\"data: x\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:0}",
			"event=\"data: x\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:1}",
			"kept=[\"\" \"data: x\" \"\"]",
		}},
	{name: "read error without data", cfg: p4Config(64, 1024, 4096), steps: 2,
		reads: []p4Read{{err: errP4Read}},
		want: []string{
			"event=\"\" nil=true err=p4 read failed",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:0 EventsProcessed:0}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:0 EventsProcessed:0}",
			"kept=[\"\" \"\"]",
		}},
	{name: "read error with a whole event", cfg: p4Config(64, 1024, 4096), steps: 2,
		reads: []p4Read{{data: "data: a\n\n", err: errP4Read}},
		want: []string{
			"event=\"data: a\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:9 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:1}",
			"kept=[\"data: a\\n\\n\" \"\"]",
		}},
	{name: "empty stream", cfg: p4Config(64, 1024, 4096), steps: 2,
		want: []string{
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:0 EventsProcessed:0}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:0 EventsProcessed:0}",
			"kept=[\"\" \"\"]",
		}},
	{name: "largest event size is kept", cfg: p4Config(64, 1024, 4096), steps: 3,
		reads: []p4Read{{data: "data: long-event\n\n"}, {data: "data: s\n\n"}},
		want: []string{
			"event=\"data: long-event\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:18 CurrentBuffer:64 AccumulatedBytes:18 EventsProcessed:1}",
			"event=\"data: s\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:18 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:2}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:18 CurrentBuffer:64 AccumulatedBytes:9 EventsProcessed:2}",
			"kept=[\"data: long-event\\n\\n\" \"data: s\\n\\n\" \"\"]",
		}},
	{name: "scanner overflow grows and reads direct", cfg: p4Config(16, 64, 4096), steps: 3,
		reads: []p4Read{{data: "data: " + strings.Repeat("x", 34) + "\n\ndata: z\n\n"}},
		want: []string{
			"event=\"data: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\\n\\n\" nil=false err=<nil>",
			"  scanner=false size=24 buf=24 pooled=false acc=\"data: z\\n\\n\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:51 EventsProcessed:0}",
			"event=\"data: z\\n\\n\" nil=false err=<nil>",
			"  scanner=false size=24 buf=24 pooled=false acc=\"\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:51 EventsProcessed:0}",
			"event=\"\" nil=true err=EOF",
			"  scanner=false size=24 buf=24 pooled=false acc=\"\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:51 EventsProcessed:0}",
			"kept=[\"data: xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\\n\\n\" \"data: z\\n\\n\" \"\"]",
		}},
	{name: "event completing past the overflow limit stays in scanner mode", cfg: p4Config(64, 64, 4096), steps: 2,
		reads: []p4Read{{data: "data: " + strings.Repeat("q", 20) + "\n\n"}},
		want: []string{
			"event=\"data: qqqqqqqqqqqqqqqqqqqq\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:28 CurrentBuffer:64 AccumulatedBytes:28 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:28 CurrentBuffer:64 AccumulatedBytes:28 EventsProcessed:1}",
			"kept=[\"data: qqqqqqqqqqqqqqqqqqqq\\n\\n\" \"\"]",
		}},
	{name: "scanner overflow at the cap does not grow", cfg: p4Config(64, 64, 4096), steps: 2,
		reads: []p4Read{{data: "data: " + strings.Repeat("y", 34)}},
		want: []string{
			"event=\"data: yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy\" nil=false err=<nil>",
			"  scanner=false size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:40 EventsProcessed:0}",
			"event=\"\" nil=true err=EOF",
			"  scanner=false size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:64 AccumulatedBytes:40 EventsProcessed:0}",
			"kept=[\"data: yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy\" \"\"]",
		}},
	{name: "overflow wins over max accumulated", cfg: p4Config(16, 64, 20), steps: 2,
		reads: []p4Read{{data: "data: " + strings.Repeat("o", 26)}},
		want: []string{
			"event=\"data: oooooooooooooooooooooooooo\" nil=false err=<nil>",
			"  scanner=false size=24 buf=24 pooled=false acc=\"\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:32 EventsProcessed:0}",
			"event=\"\" nil=true err=EOF",
			"  scanner=false size=24 buf=24 pooled=false acc=\"\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:32 EventsProcessed:0}",
			"kept=[\"data: oooooooooooooooooooooooooo\" \"\"]",
		}},
	{name: "overflow limit is exclusive", cfg: p4Config(16, 64, 4096), steps: 2,
		reads: []p4Read{{data: "data: " + strings.Repeat("e", 10)}},
		want: []string{
			"event=\"data: eeeeeeeeee\" nil=false err=<nil>",
			"  scanner=true size=16 buf=16 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:16 CurrentBuffer:16 AccumulatedBytes:16 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=16 buf=16 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:16 CurrentBuffer:16 AccumulatedBytes:16 EventsProcessed:1}",
			"kept=[\"data: eeeeeeeeee\" \"\"]",
		}},
	{name: "max accumulated is inclusive", cfg: p4Config(16, 1024, 32), steps: 2,
		reads: []p4Read{{data: "data: " + strings.Repeat("i", 26)}},
		want: []string{
			"event=\"data: iiiiiiiiiiiiiiiiiiiiiiiiii\" nil=false err=<nil>",
			"  scanner=true size=16 buf=16 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:32 CurrentBuffer:16 AccumulatedBytes:32 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=16 buf=16 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:32 CurrentBuffer:16 AccumulatedBytes:32 EventsProcessed:1}",
			"kept=[\"data: iiiiiiiiiiiiiiiiiiiiiiiiii\" \"\"]",
		}},
	{name: "max accumulated in scanner mode", cfg: p4Config(16, 1024, 20), steps: 1,
		reads: []p4Read{{data: "data: " + strings.Repeat("m", 34)}},
		want: []string{
			"event=\"\" nil=true err=SSE event exceeds maximum size: accumulated 0 MB exceeds max 0 MB",
			"  scanner=true size=16 buf=16 pooled=false acc=\"data: mmmmmmmmmmmmmmmmmmmmmmmmmm\" accNil=false metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:16 AccumulatedBytes:32 EventsProcessed:0}",
			"kept=[\"\"]",
		}},
	{name: "max accumulated in direct mode", cfg: p4Config(16, 64, 40), steps: 1,
		reads: []p4Read{{data: "data: " + strings.Repeat("d", 54)}},
		want: []string{
			"event=\"\" nil=true err=SSE event exceeds maximum size: accumulated 0 MB exceeds max 0 MB",
			"  scanner=false size=24 buf=24 pooled=false acc=\"data: dddddddddddddddddddddddddddddddddddddddddddddddddd\" accNil=false metrics={BufferResizes:1 MaxEventSize:0 CurrentBuffer:24 AccumulatedBytes:56 EventsProcessed:0}",
			"kept=[\"\"]",
		}},
	{name: "data after EOF reuses the returned event's memory", cfg: p4Config(64, 1024, 4096), steps: 2,
		reads: []p4Read{{data: "data: t", err: io.EOF}, {data: "XY\n\n"}},
		want: []string{
			"event=\"data: t\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:7 EventsProcessed:1}",
			"event=\"XY\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=64 buf=64 pooled=false acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:7 CurrentBuffer:64 AccumulatedBytes:4 EventsProcessed:2}",
			"kept=[\"XY\\n\\n: t\" \"XY\\n\\n\"]",
		}},
	{name: "default config", steps: 2,
		reads: []p4Read{{data: "data: {\"type\":\"ADDED\"}\n\n"}},
		want: []string{
			"event=\"data: {\\\"type\\\":\\\"ADDED\\\"}\\n\\n\" nil=false err=<nil>",
			"  scanner=true size=262144 buf=262144 pooled=true acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:24 CurrentBuffer:262144 AccumulatedBytes:24 EventsProcessed:1}",
			"event=\"\" nil=true err=EOF",
			"  scanner=true size=262144 buf=262144 pooled=true acc=\"\" accNil=false metrics={BufferResizes:0 MaxEventSize:24 CurrentBuffer:262144 AccumulatedBytes:24 EventsProcessed:1}",
			"kept=[\"data: {\\\"type\\\":\\\"ADDED\\\"}\\n\\n\" \"\"]",
		}},
}

// The error text divides by MB, so only a stream over 1 MB shows its numbers.
func TestChar_P4_ReadEvent_TooLargeTextInMB(t *testing.T) {
	r := NewAccumulatingSSEReader(&p4Stream{reads: []p4Read{{data: strings.Repeat("z", 3*MB)}}},
		p4Config(1*MB, 64*MB, 1*MB))
	event, err := r.ReadEvent()
	want := "event=\"\" nil=true err=SSE event exceeds maximum size: accumulated 2 MB exceeds max 1 MB"
	if got := p4Event(event, err); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if !errors.Is(err, ErrEventTooLarge) {
		t.Errorf("error %v does not wrap ErrEventTooLarge", err)
	}
	if r.metrics.AccumulatedBytes != 2*MB || r.metrics.EventsProcessed != 0 {
		t.Errorf("metrics %+v", *r.metrics)
	}
}

func TestChar_P4_TryScanner_OffDoesNothing(t *testing.T) {
	stream := &p4Stream{reads: []p4Read{{data: "data: a\n\n"}}}
	r := NewAccumulatingSSEReader(stream, p4Config(64, 1024, 4096))
	r.useScanner = false
	before := p4State(r)
	event, err := r.tryScanner()
	if got := p4Event(event, err); got != "event=\"\" nil=true err=<nil>" {
		t.Errorf("tryScanner with the scanner off: %s", got)
	}
	if after := p4State(r); after != before || len(stream.reads) != 1 {
		t.Errorf("state changed: %s -> %s, reads left %d", before, after, len(stream.reads))
	}
}

// p4Ctor prints every field the constructor sets.
func p4Ctor(r *AccumulatingSSEReader, stream io.ReadCloser) string {
	return fmt.Sprintf("stream=%t buf=%d pooled=%t shared=%t acc=%d/%d size=%d metrics=%+v scanner=%t bufReader=%d",
		r.stream == stream, len(r.buffer), r.pooledBuffer != nil,
		r.pooledBuffer != nil && &r.buffer[0] == &(*r.pooledBuffer)[0],
		len(r.accumulated), cap(r.accumulated), r.bufferSize, *r.metrics, r.useScanner, r.bufReader.Size())
}

func TestChar_P4_NewReader_NilConfigUsesDefaultsAndPool(t *testing.T) {
	stream := &p4Stream{}
	r := NewAccumulatingSSEReader(stream, nil)
	defer r.Close()
	if !reflect.DeepEqual(r.config, DefaultSSEConfig()) {
		t.Errorf("config = %+v, want the defaults", *r.config)
	}
	want := "stream=true buf=262144 pooled=true shared=true acc=0/262144 size=262144 " +
		"metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:262144 AccumulatedBytes:0 EventsProcessed:0} " +
		"scanner=true bufReader=262144"
	if got := p4Ctor(r, stream); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestChar_P4_NewReader_CustomSizeSkipsPool(t *testing.T) {
	stream := &p4Stream{}
	cfg := p4Config(4*KB, 1*MB, 2*MB)
	r := NewAccumulatingSSEReader(stream, cfg)
	if r.config != cfg {
		t.Error("a given config must be kept as the same pointer")
	}
	want := "stream=true buf=4096 pooled=false shared=false acc=0/4096 size=4096 " +
		"metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:4096 AccumulatedBytes:0 EventsProcessed:0} " +
		"scanner=true bufReader=4096"
	if got := p4Ctor(r, stream); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Only InitialBuffer decides whether the pool is used; the other fields do not.
func TestChar_P4_NewReader_DefaultSizeCustomConfigUsesPool(t *testing.T) {
	stream := &p4Stream{}
	r := NewAccumulatingSSEReader(stream, p4Config(DefaultInitialBufferV2, 1*MB, 2*MB))
	defer r.Close()
	want := "stream=true buf=262144 pooled=true shared=true acc=0/262144 size=262144 " +
		"metrics={BufferResizes:0 MaxEventSize:0 CurrentBuffer:262144 AccumulatedBytes:0 EventsProcessed:0} " +
		"scanner=true bufReader=262144"
	if got := p4Ctor(r, stream); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

type p4LineCase struct {
	name  string
	reads []p4Read
	want  string
}

var p4LineCases = []p4LineCase{
	{name: "data line forms", want: "line=\"a\\nb\\n c\\n\\nd\\r\" err=<nil>",
		reads: []p4Read{{data: "data:a\ndata: b\ndata:  c\ndata:\nid: 1\nevent: x\ndatax\n: c\n data: no\ndata: d\r\n\n"}}},
	{name: "comment only", want: "line=\"\" err=<nil>", reads: []p4Read{{data: ": comment\n\n"}}},
	{name: "partial event at EOF", want: "line=\"x\" err=<nil>", reads: []p4Read{{data: "data: x"}}},
	{name: "empty stream", want: "line=\"\" err=EOF"},
	{name: "read error", want: "line=\"\" err=p4 read failed", reads: []p4Read{{data: "data: x", err: errP4Read}}},
}

func TestChar_P4_ReadLine(t *testing.T) {
	for _, tc := range p4LineCases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewAccumulatingSSEReader(p4NewStream(tc.reads), p4Config(64, 1024, 4096))
			line, err := r.ReadLine()
			if got := fmt.Sprintf("line=%q err=%v", line, err); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// p4EventsServer answers every request with status and body and records each RequestURI.
func p4EventsServer(t *testing.T, status int, body string) (*ApplicationService, *[]string) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.RequestURI)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return NewApplicationService(&model.Server{BaseURL: server.URL, Token: "p4-token"}), &seen
}

// p4Events prints a ListEvents result, telling a nil slice from an empty one.
func p4Events(events []model.ResourceEvent, err error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "n=%d nil=%t err=%v", len(events), events == nil, err)
	for _, e := range events {
		fmt.Fprintf(&b, "\n  %s|%s|%q|%d|%s", e.Type, e.Reason, e.Message, e.Count, e.LastSeen.Format("2006-01-02T15:04:05Z07:00"))
	}
	return b.String()
}

type p4QueryCase struct {
	name   string
	params ListEventsParams
	want   string
}

var p4QueryCases = []p4QueryCase{
	{name: "app only", params: ListEventsParams{AppName: "demo"},
		want: "GET /api/v1/applications/demo/events"},
	{name: "escaped app name", params: ListEventsParams{AppName: "a b/c?"},
		want: "GET /api/v1/applications/a%20b%2Fc%3F/events"},
	{name: "app namespace", params: ListEventsParams{AppName: "demo", AppNamespace: "team-a"},
		want: "GET /api/v1/applications/demo/events?appNamespace=team-a"},
	{name: "resource with namespaces", params: ListEventsParams{AppName: "demo", AppNamespace: "team-a",
		ResourceUID: "u-1", ResourceName: "web", ResourceNamespace: "ns 1"},
		want: "GET /api/v1/applications/demo/events?appNamespace=team-a&resourceName=web&resourceNamespace=ns+1&resourceUID=u-1"},
	{name: "cluster-scoped resource", params: ListEventsParams{AppName: "demo", ResourceUID: "u-2", ResourceName: "ns"},
		want: "GET /api/v1/applications/demo/events?resourceName=ns&resourceNamespace=&resourceUID=u-2"},
}

func TestChar_P4_ListEvents_RequestURI(t *testing.T) {
	for _, tc := range p4QueryCases {
		t.Run(tc.name, func(t *testing.T) {
			svc, seen := p4EventsServer(t, http.StatusOK, "{\"items\":[]}")
			events, err := svc.ListEvents(context.Background(), tc.params)
			if got := p4Events(events, err); got != "n=0 nil=false err=<nil>" {
				t.Errorf("result: %s", got)
			}
			if got := strings.Join(*seen, ","); got != tc.want {
				t.Errorf("request\ngot  %s\nwant %s", got, tc.want)
			}
		})
	}
}

var p4BadParams = []ListEventsParams{
	{AppName: "demo", ResourceUID: "u"},
	{AppName: "demo", ResourceName: "n"},
	{AppName: "demo", ResourceNamespace: "ns"},
	{AppName: "demo", ResourceUID: "u", ResourceNamespace: "ns"},
	{AppName: "demo", ResourceName: "n", ResourceNamespace: "ns"},
}

func TestChar_P4_ListEvents_PartialResourceRejectedBeforeHTTP(t *testing.T) {
	for i, params := range p4BadParams {
		svc, seen := p4EventsServer(t, http.StatusOK, "{\"items\":[]}")
		events, err := svc.ListEvents(context.Background(), params)
		want := fmt.Sprintf("n=0 nil=true err=resource events require uid and name (got uid=%q name=%q namespace=%q)",
			params.ResourceUID, params.ResourceName, params.ResourceNamespace)
		if got := p4Events(events, err); got != want {
			t.Errorf("case %d\ngot  %s\nwant %s", i, got, want)
		}
		if len(*seen) != 0 {
			t.Errorf("case %d sent %v", i, *seen)
		}
	}
}

type p4BodyCase struct {
	name string
	body string
	want string
}

var p4BodyCases = []p4BodyCase{
	{name: "null", body: "null", want: "n=0 nil=false err=<nil>"},
	{name: "empty object", body: "{}", want: "n=0 nil=false err=<nil>"},
	{name: "not JSON events", body: "\"text\"",
		want: "n=0 nil=true err=failed to parse events response: json: cannot unmarshal string into Go value of type []api.wireEvent"},
	{name: "bad item field", body: "{\"items\":[{\"count\":\"many\"}]}",
		want: "n=0 nil=true err=failed to parse events response: json: cannot unmarshal object into Go value of type []api.wireEvent"},
	{name: "items object", body: p4EventItems("{\"items\":", "}"), want: p4EventsWant},
	{name: "bare array", body: p4EventItems("", ""), want: p4EventsWant},
}

func p4EventItems(prefix, suffix string) string {
	return prefix + "[" +
		"{\"type\":\"Normal\",\"reason\":\"Old\",\"message\":\"a\",\"count\":2,\"lastTimestamp\":\"2026-01-01T10:00:00Z\"}," +
		"{\"type\":\"Warning\",\"reason\":\"Tie1\",\"message\":\"x\\n\\ty  z\",\"eventTime\":\"2026-01-02T10:00:00Z\",\"series\":{\"count\":7}}," +
		"{\"type\":\"Normal\",\"reason\":\"Tie2\",\"message\":\"rev 0123456789abcdef0123456789abcdef01234567 done\",\"lastTimestamp\":\"2026-01-02T10:00:00Z\"}," +
		"{\"type\":\"Normal\",\"reason\":\"Zero\",\"series\":{\"count\":0}}" +
		"]" + suffix
}

const p4EventsWant = "n=4 nil=false err=<nil>" +
	"\n  Warning|Tie1|\"x y z\"|7|2026-01-02T10:00:00Z" +
	"\n  Normal|Tie2|\"rev 01234567 done\"|1|2026-01-02T10:00:00Z" +
	"\n  Normal|Old|\"a\"|2|2026-01-01T10:00:00Z" +
	"\n  Normal|Zero|\"\"|1|0001-01-01T00:00:00Z"

func TestChar_P4_ListEvents_ResponseBodies(t *testing.T) {
	for _, tc := range p4BodyCases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := p4EventsServer(t, http.StatusOK, tc.body)
			events, err := svc.ListEvents(context.Background(), ListEventsParams{AppName: "demo"})
			if got := p4Events(events, err); got != tc.want {
				t.Errorf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestChar_P4_ListEvents_ClientErrorIsWrapped(t *testing.T) {
	svc, seen := p4EventsServer(t, http.StatusNotFound, "{\"error\":\"app not found\"}")
	events, err := svc.ListEvents(context.Background(), ListEventsParams{AppName: "gone"})
	if events != nil || err == nil {
		t.Fatalf("got events=%v err=%v", events, err)
	}
	const prefix = "failed to list events for application gone: "
	if !strings.HasPrefix(err.Error(), prefix) {
		t.Errorf("error %q lacks prefix %q", err.Error(), prefix)
	}
	inner := errors.Unwrap(err)
	if inner == nil || err.Error() != prefix+inner.Error() {
		t.Errorf("error is not the client error wrapped with %%w: %v", err)
	}
	if len(*seen) != 1 {
		t.Errorf("requests %v, want 1", *seen)
	}
}
