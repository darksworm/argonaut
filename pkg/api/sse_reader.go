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

const (
	KB = 1024
	MB = 1024 * KB

	DefaultInitialBufferV2 = 256 * KB
	DefaultMaxBufferV2     = 16 * MB
	DefaultMaxAccumulated  = 32 * MB

	SmallGrowthIncrement  = 256 * KB
	MediumGrowthIncrement = 512 * KB
	LargeGrowthIncrement  = 1 * MB
	XLargeGrowthIncrement = 2 * MB
)

var (
	ErrEventTooLarge  = errors.New("SSE event exceeds maximum size")
	ErrBufferOverflow = errors.New("buffer overflow, growing")
	ErrStreamClosed   = errors.New("SSE stream closed")
)

type SSEConfig struct {
	InitialBuffer  int
	MaxBuffer      int
	MaxAccumulated int
	GrowthStrategy string

	SmallGrowth  int
	MediumGrowth int
	LargeGrowth  int
	XLargeGrowth int
}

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

type SSEMetrics struct {
	BufferResizes    int
	MaxEventSize     int
	CurrentBuffer    int
	AccumulatedBytes int
	EventsProcessed  int
}

var bufferPool = sync.Pool{
	New: func() interface{} {
		buffer := make([]byte, DefaultInitialBufferV2)
		return &buffer
	},
}

type AccumulatingSSEReader struct {
	stream       io.ReadCloser
	buffer       []byte
	pooledBuffer *[]byte
	accumulated  []byte
	bufferSize   int
	config       *SSEConfig
	metrics      *SSEMetrics
	bufReader    *bufio.Reader
	useScanner   bool
}

func (r *AccumulatingSSEReader) releaseBufferToPool() {
	if r.pooledBuffer != nil {
		bufferPool.Put(r.pooledBuffer)
		r.pooledBuffer = nil
	}
}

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

	reader.bufReader = bufio.NewReaderSize(stream, config.InitialBuffer)

	return reader
}

func sseInitialBuffer(config *SSEConfig) ([]byte, *[]byte) {
	if config.InitialBuffer == DefaultInitialBufferV2 {
		pooledBuffer := bufferPool.Get().(*[]byte)
		return *pooledBuffer, pooledBuffer
	}
	return make([]byte, config.InitialBuffer), nil
}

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

func (r *AccumulatingSSEReader) tryScanner() ([]byte, error) {
	if !r.useScanner {
		return nil, nil
	}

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

func (r *AccumulatingSSEReader) switchToDirectReading() {
	r.useScanner = false
	if r.bufferSize < r.config.MaxBuffer {
		r.growBuffer()
	}
}

func (r *AccumulatingSSEReader) recordScannedEvent(event []byte) {
	r.metrics.EventsProcessed++
	if len(event) > r.metrics.MaxEventSize {
		r.metrics.MaxEventSize = len(event)
	}
}

func (r *AccumulatingSSEReader) readEventFromBufReader() ([]byte, error) {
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

func (r *AccumulatingSSEReader) eventAtReadError(err error) ([]byte, error) {
	if err != io.EOF {
		return nil, err
	}
	if len(r.accumulated) > 0 {
		event := r.accumulated
		r.accumulated = r.accumulated[:0]
		return event, nil
	}
	return nil, io.EOF
}

func (r *AccumulatingSSEReader) readDirectUntilEventEnd() ([]byte, error) {
	return r.readEventFromBufReader()
}

func (r *AccumulatingSSEReader) ReadEvent() ([]byte, error) {
	if r.useScanner {
		event, err := r.tryScanner()
		if event != nil || (err != nil && err != io.EOF) {
			return event, err
		}
		if err == io.EOF {
			return r.takeAccumulatedAtEOF()
		}
	}

	return r.readDirectUntilEventEnd()
}

func (r *AccumulatingSSEReader) takeAccumulatedAtEOF() ([]byte, error) {
	if len(r.accumulated) > 0 {
		event := r.accumulated
		r.accumulated = nil
		return event, io.EOF
	}
	return nil, io.EOF
}

func (r *AccumulatingSSEReader) ReadLine() (string, error) {
	event, err := r.ReadEvent()
	if err != nil {
		return "", err
	}
	return joinDataLines(event), nil
}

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

func dataLinePayload(line []byte) []byte {
	dataContent := bytes.TrimPrefix(line, []byte("data:"))
	if len(dataContent) > 0 && dataContent[0] == ' ' {
		dataContent = dataContent[1:]
	}
	return dataContent
}

func (r *AccumulatingSSEReader) Close() error {
	r.releaseBufferToPool()
	if r.stream != nil {
		stream := r.stream
		r.stream = nil
		return stream.Close()
	}
	return nil
}

func (r *AccumulatingSSEReader) Metrics() SSEMetrics {
	return *r.metrics
}

type StreamResponse struct {
	Body    io.ReadCloser
	Headers map[string][]string
}
