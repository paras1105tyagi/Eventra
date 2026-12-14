package httpjson

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
)

const maxBodyBytes = 1 << 20

type decodeError struct {
	status  int
	message string
}

func Decode[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	return DecodeWithLimit[T](w, r, maxBodyBytes)
}

func DecodeWithLimit[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	value, err := decode[T](w, r, limit)
	if err != nil {
		Error(w, err.status, "invalid_request", err.message)
		var zero T
		return zero, false
	}
	return value, true
}

func decode[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, *decodeError) {
	var value T

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return value, &decodeError{status: http.StatusUnsupportedMediaType, message: "Content-Type must be application/json"}
	}

	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&value); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return value, &decodeError{status: http.StatusRequestEntityTooLarge, message: "request body is too large"}
		}
		return value, &decodeError{status: http.StatusBadRequest, message: "request body must be a valid JSON object with known fields"}
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return value, &decodeError{status: http.StatusBadRequest, message: "request body must contain a single JSON object"}
	}

	return value, nil
}

func Write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func Error(w http.ResponseWriter, status int, code, message string) {
	Write(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}
