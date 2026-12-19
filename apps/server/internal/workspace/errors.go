package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// workspace 만 오류 형식이 다르다 (Python middleware/error_handler.py): 라우팅 404·405 를 포함한 모든 HTTPException 이
// {"error": {"code", "message", "status", "request_id", "timestamp"[, "details"]}} 다. gateway TFC 가 error.message 를 읽는다.

var statusCodes = map[int]string{
	400: "BAD_REQUEST", 401: "UNAUTHORIZED", 403: "FORBIDDEN", 404: "NOT_FOUND", 405: "METHOD_NOT_ALLOWED",
	409: "CONFLICT", 422: "VALIDATION_ERROR", 429: "RATE_LIMITED", 500: "INTERNAL_ERROR", 502: "BAD_GATEWAY",
	503: "SERVICE_UNAVAILABLE", 504: "GATEWAY_TIMEOUT",
}

func statusCode(status int) string {
	if c, ok := statusCodes[status]; ok {
		return c
	}
	return fmt.Sprintf("HTTP_%d", status)
}

// requestID 는 X-Request-ID 헤더, 없으면 uuid4().hex 다 (헤더가 빈 값이어도 그 값을 쓴다).
func requestID(r *http.Request) string {
	if v, ok := r.Header["X-Request-Id"]; ok && len(v) > 0 {
		return v[0]
	}
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return hex.EncodeToString(b)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, message string, details any) {
	body := pyjson.KV("code", statusCode(status), "message", message, "status", status, "request_id", requestID(r),
		"timestamp", pytime.IsoFormat(time.Now().UTC()))
	if details != nil {
		body = append(body, pyjson.KV("details", details)...)
	}
	httpapi.JSON(w, status, pyjson.KV("error", body))
}

// httpError 는 HTTPException(status, detail) 이다: 메시지는 detail, 비면 코드.
func httpError(w http.ResponseWriter, r *http.Request, status int, detail string) {
	if detail == "" {
		detail = statusCode(status)
	}
	writeError(w, r, status, detail, nil)
}

// validationError 는 RequestValidationError 다: details 는 loc·msg·type 만 (input·ctx 는 빠진다).
func validationError(w http.ResponseWriter, r *http.Request, errs []httpapi.ValidationError) {
	details := make([]pyjson.Object, len(errs))
	for i, e := range errs {
		details[i] = pyjson.KV("loc", e.Loc, "msg", e.Msg, "type", e.Type)
	}
	writeError(w, r, http.StatusUnprocessableEntity, "Request validation failed", details)
}

// internalError 는 처리하지 않은 예외다.
func internalError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	id := requestID(r)
	log.Error("Unhandled exception request_id="+id, "error", err.Error())
	r.Header.Set("X-Request-ID", id) // 로그와 응답이 같은 id 를 쓰게
	writeError(w, r, http.StatusInternalServerError, "An unexpected error occurred", nil)
}
