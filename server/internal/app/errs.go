package app

import (
	"fmt"
	"net/http"
)

// APIError 是统一的接口错误结构，最终输出 {code,message,field?,request_id?,...extra}。
type APIError struct {
	Status  int
	Code    string
	Message string
	Field   string
	Extra   map[string]any
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }

func errUnauth(code, msg string) *APIError {
	return &APIError{Status: http.StatusUnauthorized, Code: code, Message: msg}
}

func errForbidden(msg string) *APIError {
	return &APIError{Status: http.StatusForbidden, Code: "FORBIDDEN", Message: msg}
}

func errNotFound(msg string) *APIError {
	return &APIError{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: msg}
}

func errValidation(field, format string, args ...any) *APIError {
	return &APIError{Status: http.StatusUnprocessableEntity, Code: "VALIDATION_ERROR", Message: fmt.Sprintf(format, args...), Field: field}
}

func errConflict(code, msg string, extra map[string]any) *APIError {
	return &APIError{Status: http.StatusConflict, Code: code, Message: msg, Extra: extra}
}

func errUnprocessable(code, msg string, extra map[string]any) *APIError {
	return &APIError{Status: http.StatusUnprocessableEntity, Code: code, Message: msg, Extra: extra}
}

func errTooMany(msg string, retryAfter int) *APIError {
	return &APIError{Status: http.StatusTooManyRequests, Code: "TOO_MANY_REQUESTS", Message: msg, Extra: map[string]any{"retry_after": retryAfter}}
}

func errCodeService() *APIError {
	return &APIError{Status: http.StatusServiceUnavailable, Code: "CODE_SERVICE_UNAVAILABLE", Message: "动态码服务暂不可用，请稍后重试或联系带队人走人工核对"}
}

func errInternal(msg string) *APIError {
	return &APIError{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: msg}
}
