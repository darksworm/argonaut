package api

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Size constants
const (
	KB = 1024
	MB = 1024 * KB

	// Buffer size defaults
	DefaultInitialBufferV2 = 256 * KB // Start with 256KB
	DefaultMaxBufferV2     = 16 * MB  // Maximum single buffer size
	DefaultMaxAccumulated  = 32 * MB  // Maximum accumulated event size

	// Growth increments for adaptive strategy
	SmallGrowthIncrement  = 256 * KB // For buffers < 1MB
	MediumGrowthIncrement = 512 * KB // For buffers 1-4MB
	LargeGrowthIncrement  = 1 * MB   // For buffers 4-8MB
	XLargeGrowthIncrement = 2 * MB   // For buffers > 8MB
)

// Common SSE error types
var (
	ErrEventTooLarge  = errors.New("SSE event exceeds maximum size")
	ErrBufferOverflow = errors.New("buffer overflow, growing")
	ErrStreamClosed   = errors.New("SSE stream closed")
)

// SSEConfig holds configuration for SSE processing
type SSEConfig struct {
	InitialBuffer  int    // Start size (default 256KB)
	MaxBuffer      int    // Max single buffer (default 16MB)
	MaxAccumulated int    // Max accumulated event (default 32MB)
	GrowthStrategy string // "adaptive" (default) or "fixed"

	// Adaptive growth sizes
	SmallGrowth  int // 256KB for < 1MB
	MediumGrowth int // 512KB for 1-4MB
	LargeGrowth  int // 1MB for 4-8MB
	XLargeGrowth int // 2MB for > 8MB
}

// DefaultSSEConfig returns the default SSE configuration
func DefaultSSEConfig() *SSEConfig {
	return &SSEConfig{
		InitialBuffer:  DefaultInitialBufferV2,
		MaxBuffer:      DefaultMaxBufferV2,
		MaxAccumulated: DefaultMaxAccumulated,
		GrowthStrategy: "adaptive",
		SmallGrowth:    SmallGrowthIncrement,
		MediumGrowth:   MediumGrowthIncrement,
		LargeGrowth:    LargeGrowthIncrement,
		XLargeGrowth:   XLargeGrowthIncrement,
	}
}

// SSEMetrics tracks SSE processing metrics
type SSEMetrics struct {
	BufferResizes    int
	MaxEventSize     int
	CurrentBuffer    int
	AccumulatedBytes int
	EventsProcessed  int
}

// Buffer pool for reducing GC pressure. Holds *[]byte rather than []byte so
// Get/Put circulate a pointer instead of boxing the slice header on every Put
// (staticcheck SA6002).
var bufferPool = sync.Pool{
	New: func() interface{} {
		buffer := make([]byte, DefaultInitialBufferV2)
		return &buffer
	},
}

// AccumulatingSSEReader reads SSE events without data loss on buffer overflow
type AccumulatingSSEReader struct {
	stream       io.ReadCloser
	buffer       []byte  // Current read buffer
	pooledBuffer *[]byte // Pool pointer buffer was obtained under; nil once returned
	accumulated  []byte  // Partial event accumulator
	bufferSize   int     // Current buffer size
	config       *SSEConfig
	metrics      *SSEMetrics
	bufReader    *bufio.Reader // Unified reader for both scanning and direct reads
	useScanner   bool          // Whether to use scanner mode
}

// releaseBufferToPool returns the pooled buffer, if any, and marks it returned
// so a later grow or double Close cannot hand the same buffer out twice.
func (r *AccumulatingSSEReader) releaseBufferToPool() {
	if r.pooledBuffer != nil {
		bufferPool.Put(r.pooledBuffer)
		r.pooledBuffer = nil
	}
}

// NewAccumulatingSSEReader creates a new SSE reader that handles large events gracefully
func NewAccumulatingSSEReader(stream io.ReadCloser, config *SSEConfig) *AccumulatingSSEReader {
	if config == nil {
		config = DefaultSSEConfig()
	}

	buffer, pooledBuffer := sseInitialBuffer(config)
	reader := &AccumulatingSSEReader{
		stream:       stream,
		buffer:       buffer,
		pooledBuffer: pooledBuffer,
		accumulated:  make([]byte, 0, config.InitialBuffer),
		bufferSize:   config.InitialBuffer,
		config:       config,
		metrics: &SSEMetrics{
			CurrentBuffer: config.InitialBuffer,
		},
		useScanner: true,
	}

	// Create unified buffer reader to prevent data loss during transitions
	reader.bufReader = bufio.NewReaderSize(stream, config.InitialBuffer)

	return reader
}

// sseInitialBuffer takes the buffer from the pool when it matches the pool's
// default size; the pointer is nil for a buffer made outside the pool.
func sseInitialBuffer(config *SSEConfig) ([]byte, *[]byte) {
	if config.InitialBuffer == DefaultInitialBufferV2 {
		pooledBuffer := bufferPool.Get().(*[]byte)
		return *pooledBuffer, pooledBuffer
	}
	return make([]byte, config.InitialBuffer), nil
}

// calculateNextBufferSize determines the next buffer size using adaptive growth
func (r *AccumulatingSSEReader) calculateNextBufferSize() int {
	current := r.bufferSize

	var increment int
	switch {
	case current < 1*MB:
		increment = r.config.SmallGrowth
	case current < 4*MB:
		increment = r.config.MediumGrowth
	case current < 8*MB:
		increment = r.config.LargeGrowth
	default:
		increment = r.config.XLargeGrowth
	}

	newSize := current + increment
	if newSize > r.config.MaxBuffer {
		newSize = r.config.MaxBuffer
	}

	return newSize
}

// growBuffer increases the buffer size adaptively
func (r *AccumulatingSSEReader) growBuffer() error {
	if r.bufferSize >= r.config.MaxBuffer {
		return fmt.Errorf("%w: current size %d MB, max %d MB",
			ErrEventTooLarge, r.bufferSize/MB, r.config.MaxBuffer/MB)
	}

	newSize := r.calculateNextBufferSize()

	r.releaseBufferToPool()

	r.buffer = make([]byte, newSize)
	r.bufferSize = newSize
	r.metrics.BufferResizes++
	r.metrics.CurrentBuffer = newSize

	return nil
}

// tryScanner attempts to read an event using scanner-like logic with bufio.Reader
func (r *AccumulatingSSEReader) tryScanner() ([]byte, error) {
	if !r.useScanner {
		return nil, nil
	}

	// Read event using bufio.Reader directly to avoid data loss
	event, err := r.readEventFromBufReader()
	if err == ErrBufferOverflow {
		r.switchToDirectReading()
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if event != nil {
		r.recordScannedEvent(event)
	}

	return event, nil
}

// switchToDirectReading leaves scanner mode after a buffer overflow and grows
// the buffer for the direct reads that follow.
func (r *AccumulatingSSEReader) switchToDirectReading() {
	r.useScanner = false
	if r.bufferSize < r.config.MaxBuffer {
		r.growBuffer()
	}
}

// recordScannedEvent counts an event read in scanner mode and tracks the largest one.
func (r *AccumulatingSSEReader) recordScannedEvent(event []byte) {
	r.metrics.EventsProcessed++
	if len(event) > r.metrics.MaxEventSize {
		r.metrics.MaxEventSize = len(event)
	}
}

// readEventFromBufReader reads an event using the bufio.Reader for consistent buffering
func (r *AccumulatingSSEReader) readEventFromBufReader() ([]byte, error) {
	// If we have leftover data from previous event, check it first
	if len(r.accumulated) > 0 {
		if event, ok := r.takeBufferedEvent(); ok {
			return event, nil
		}
	}

	for {
		n, err := r.bufReader.Read(r.buffer)
		if event, limitErr := r.accumulateRead(n); event != nil || limitErr != nil {
			return event, limitErr
		}
		if err != nil {
			return r.eventAtReadError(err)
		}
	}
}

// takeBufferedEvent cuts the first complete event off the accumulator and
// keeps the rest for the next call; ok is false when no event is complete.
func (r *AccumulatingSSEReader) takeBufferedEvent() (event []byte, ok bool) {
	idx := bytes.Index(r.accumulated, []byte("\n\n"))
	if idx < 0 {
		return nil, false
	}
	event = make([]byte, idx+2)
	copy(event, r.accumulated[:idx+2])

	remainder := r.accumulated[idx+2:]
	r.accumulated = r.accumulated[:0]
	if len(remainder) > 0 {
		r.accumulated = append(r.accumulated, remainder...)
	}

	return event, true
}

// accumulateRead appends the n bytes just read and returns the event they
// complete, or the error of a size limit they pass; (nil, nil) means read on.
func (r *AccumulatingSSEReader) accumulateRead(n int) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	r.accumulated = append(r.accumulated, r.buffer[:n]...)
	r.metrics.AccumulatedBytes = len(r.accumulated)

	if event, ok := r.takeBufferedEvent(); ok {
		return event, nil
	}
	return nil, r.checkAccumulatedSize()
}

// checkAccumulatedSize reports an accumulator that is too large for scanner
// mode (ErrBufferOverflow) or for any event (ErrEventTooLarge).
func (r *AccumulatingSSEReader) checkAccumulatedSize() error {
	if r.useScanner && len(r.accumulated) > r.config.MaxBuffer/4 {
		return ErrBufferOverflow
	}

	if len(r.accumulated) > r.config.MaxAccumulated {
		return fmt.Errorf("%w: accumulated %d MB exceeds max %d MB",
			ErrEventTooLarge, len(r.accumulated)/MB, r.config.MaxAccumulated/MB)
	}
	return nil
}

// eventAtReadError ends a read that hit a stream error. At EOF the partial
// event left in the accumulator becomes the final event.
func (r *AccumulatingSSEReader) eventAtReadError(err error) ([]byte, error) {
	if err != io.EOF {
		return nil, err
	}
	if len(r.accumulated) > 0 {
		event := r.accumulated
		r.accumulated = r.accumulated[:0]
		return event, nil // Return nil error so data is accessible
	}
	return nil, io.EOF
}

// readDirectUntilEventEnd reads directly for large events using the same bufio.Reader
func (r *AccumulatingSSEReader) readDirectUntilEventEnd() ([]byte, error) {
	// Use the same bufReader to maintain consistency and prevent data loss
	return r.readEventFromBufReader()
}

// ReadEvent reads the next SSE event, handling large events gracefully
func (r *AccumulatingSSEReader) ReadEvent() ([]byte, error) {
	// First try scanner-like reading for normal-sized events
	if r.useScanner {
		event, err := r.tryScanner()
		if event != nil || (err != nil && err != io.EOF) {
			return event, err
		}
		if err == io.EOF {
			return r.takeAccumulatedAtEOF()
		}
		// Scanner mode failed with buffer overflow, switched to direct reading
	}

	// Use direct reading for large events (still uses same bufReader)
	return r.readDirectUntilEventEnd()
}

// takeAccumulatedAtEOF hands out what is left in the accumulator, with io.EOF.
func (r *AccumulatingSSEReader) takeAccumulatedAtEOF() ([]byte, error) {
	if len(r.accumulated) > 0 {
		event := r.accumulated
		r.accumulated = nil
		return event, io.EOF
	}
	return nil, io.EOF
}

// ReadLine reads and concatenates all data lines from an SSE event
func (r *AccumulatingSSEReader) ReadLine() (string, error) {
	event, err := r.ReadEvent()
	if err != nil {
		return "", err
	}
	return joinDataLines(event), nil
}

// joinDataLines joins the payloads of an event's data lines with newlines.
func joinDataLines(event []byte) string {
	lines := bytes.Split(event, []byte("\n"))
	var dataLines []string

	for _, line := range lines {
		if bytes.HasPrefix(line, []byte("data:")) {
			dataLines = append(dataLines, string(dataLinePayload(line)))
		}
	}

	if len(dataLines) > 0 {
		return strings.Join(dataLines, "\n")
	}

	return ""
}

// dataLinePayload strips the "data:" prefix and at most one space after it.
func dataLinePayload(line []byte) []byte {
	dataContent := bytes.TrimPrefix(line, []byte("data:"))
	if len(dataContent) > 0 && dataContent[0] == ' ' {
		dataContent = dataContent[1:]
	}
	return dataContent
}

// Close closes the underlying stream and returns buffer to pool
func (r *AccumulatingSSEReader) Close() error {
	r.releaseBufferToPool()
	if r.stream != nil {
		stream := r.stream
		r.stream = nil
		return stream.Close()
	}
	return nil
}

// Metrics returns the current SSE processing metrics
func (r *AccumulatingSSEReader) Metrics() SSEMetrics {
	return *r.metrics
}

// StreamResponse contains the SSE stream and response headers
type StreamResponse struct {
	Body    io.ReadCloser
	Headers map[string][]string
}
