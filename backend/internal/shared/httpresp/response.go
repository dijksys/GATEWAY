package httpresp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// Envelope es el formato estándar de todas las respuestas JSON de la API.
type Envelope struct {
	Data  any            `json:"data"`
	Error *ErrorBody     `json:"error"`
	Meta  map[string]any `json:"meta"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func JSON(w http.ResponseWriter, status int, data any, errBody *ErrorBody, meta map[string]any) {
	if meta == nil {
		meta = map[string]any{}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{Data: data, Error: errBody, Meta: meta})
}

func OK(w http.ResponseWriter, data any) {
	JSON(w, http.StatusOK, data, nil, nil)
}

func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, nil, &ErrorBody{Code: code, Message: message}, nil)
}

func ErrorWithMeta(w http.ResponseWriter, status int, code, message string, meta map[string]any) {
	JSON(w, status, nil, &ErrorBody{Code: code, Message: message}, meta)
}

// DecodeJSON lee un único objeto JSON del body (máx. 1 MiB) y rechaza campos
// desconocidos. Si falla, ya escribió la respuesta 400 y devuelve false.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		message := "El cuerpo de la solicitud no es válido."
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			message = "El cuerpo de la solicitud es demasiado grande."
		}
		Error(w, http.StatusBadRequest, "invalid_body", message)
		return false
	}

	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		Error(w, http.StatusBadRequest, "invalid_body", "El cuerpo debe contener un único objeto JSON.")
		return false
	}

	return true
}
