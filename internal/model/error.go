// Package model 定义 TaskFlow 的核心数据模型、状态机、校验逻辑和错误类型。
// 本包不依赖任何内部包，是整个项目的最底层。
package model

import "fmt"

// ErrorCode 表示结构化的应用错误码，语义与 HTTP 状态码一致。
type ErrorCode int

const (
	ErrValidation  ErrorCode = 400
	ErrNotFound    ErrorCode = 404
	ErrConflict    ErrorCode = 409
	ErrInternal    ErrorCode = 500
	ErrUnavailable ErrorCode = 503
)

// AppError 是带有机器可读代码和人类可读消息的结构化错误。
type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e *AppError) Error() string { return e.Message }

func NewAppError(code ErrorCode, msg string) *AppError {
	return &AppError{Code: code, Message: msg}
}

func ValidationErrorf(format string, args ...any) *AppError {
	return &AppError{Code: ErrValidation, Message: fmt.Sprintf(format, args...)}
}

func NotFoundf(format string, args ...any) *AppError {
	return &AppError{Code: ErrNotFound, Message: fmt.Sprintf(format, args...)}
}

func Conflictf(format string, args ...any) *AppError {
	return &AppError{Code: ErrConflict, Message: fmt.Sprintf(format, args...)}
}
