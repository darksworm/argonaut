package services

import (
	cblog "github.com/charmbracelet/log"
)

type StatusLevel string

const (
	StatusLevelInfo  StatusLevel = "info"
	StatusLevelWarn  StatusLevel = "warn"
	StatusLevelError StatusLevel = "error"
	StatusLevelDebug StatusLevel = "debug"
)

type StatusMessage struct {
	Level   StatusLevel `json:"level"`
	Message string      `json:"message"`
}

type StatusChangeHandler func(message StatusMessage)

type StatusService interface {
	Info(message string)

	Warn(message string)

	Error(message string)

	Debug(message string)

	Set(message string)

	Clear()

	SetHandler(handler StatusChangeHandler)

	GetCurrentStatus() string
}

type StatusServiceImpl struct {
	handler       StatusChangeHandler
	currentStatus string
	debugEnabled  bool
}

type StatusServiceConfig struct {
	Handler      StatusChangeHandler
	DebugEnabled bool
}

func NewStatusService(config StatusServiceConfig) StatusService {
	return &StatusServiceImpl{
		handler:      config.Handler,
		debugEnabled: config.DebugEnabled,
	}
}

func (s *StatusServiceImpl) Info(message string) {
	msg := StatusMessage{
		Level:   StatusLevelInfo,
		Message: message,
	}
	s.handleMessage(msg)
}

func (s *StatusServiceImpl) Warn(message string) {
	msg := StatusMessage{
		Level:   StatusLevelWarn,
		Message: message,
	}
	s.handleMessage(msg)
}

func (s *StatusServiceImpl) Error(message string) {
	msg := StatusMessage{
		Level:   StatusLevelError,
		Message: message,
	}
	s.handleMessage(msg)
}

func (s *StatusServiceImpl) Debug(message string) {
	if !s.debugEnabled {
		return
	}

	msg := StatusMessage{
		Level:   StatusLevelDebug,
		Message: message,
	}
	s.handleMessage(msg)
}

func (s *StatusServiceImpl) Set(message string) {
	s.currentStatus = message
	s.Info(message)
}

func (s *StatusServiceImpl) Clear() {
	s.currentStatus = ""
}

func (s *StatusServiceImpl) SetHandler(handler StatusChangeHandler) {
	s.handler = handler
}

func (s *StatusServiceImpl) GetCurrentStatus() string {
	return s.currentStatus
}

func (s *StatusServiceImpl) handleMessage(msg StatusMessage) {
	logger := cblog.With("component", "status")
	switch msg.Level {
	case StatusLevelError:
		logger.Error(msg.Message)
	case StatusLevelWarn:
		logger.Warn(msg.Message)
	case StatusLevelInfo:
		logger.Info(msg.Message)
	case StatusLevelDebug:
		logger.Debug(msg.Message)
	}

	if s.handler != nil {
		s.handler(msg)
	}
}
