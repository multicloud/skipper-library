package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxBody is enough for the longest valid item, even when every character is escaped.
const maxBody = 64 << 10

// maxLists caps the GET /items answers in flight. Each holds the whole encoded list
// until the client reads it, or until the write timeout.
const maxLists = 8

// fieldError is one entry of a 422 answer: {"detail": [{"type", "loc", "msg"}]}.
type fieldError struct {
	Type string `json:"type"`
	Loc  []any  `json:"loc"`
	Msg  string `json:"msg"`
}

func newHandler(version string, s *store) http.Handler {
	mux := http.NewServeMux()
	lists := make(chan struct{}, maxLists)

	// A "GET" pattern also answers HEAD.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"name":    "go-starter",
			"version": version,
			"hint":    "Try GET /items or POST /items.",
		})
	})
	mux.HandleFunc("GET /items", func(w http.ResponseWriter, _ *http.Request) {
		select {
		case lists <- struct{}{}:
			defer func() { <-lists }()
			writeJSON(w, http.StatusOK, s.list())
		default:
			w.Header().Set("Retry-After", "1")
			writeDetail(w, http.StatusServiceUnavailable, "too many list requests, try again")
		}
	})
	mux.HandleFunc("POST /items", func(w http.ResponseWriter, r *http.Request) {
		createItem(w, r, s)
	})
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := itemID(w, r)
		if !ok {
			return
		}
		it, found := s.get(id)
		if !found {
			writeDetail(w, http.StatusNotFound, "item not found")
			return
		}
		writeJSON(w, http.StatusOK, it)
	})
	mux.HandleFunc("DELETE /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := itemID(w, r)
		if !ok {
			return
		}
		if !s.delete(id) {
			writeDetail(w, http.StatusNotFound, "item not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// The patterns without a method catch the rest, so that 404 and 405 are JSON too.
	for path, allow := range map[string]string{
		"/healthz":    "GET, HEAD",
		"/{$}":        "GET, HEAD",
		"/items":      "GET, HEAD, POST",
		"/items/{id}": "DELETE, GET, HEAD",
	} {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", allow)
			writeDetail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeDetail(w, http.StatusNotFound, "Not Found")
	})
	return cleanPathsOnly(mux)
}

// cleanPathsOnly answers 404 to a path such as //items. ServeMux would redirect it
// with an HTML body.
func cleanPathsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		clean := path.Clean(p)
		if strings.HasSuffix(p, "/") && clean != "/" {
			clean += "/"
		}
		if clean != p {
			writeDetail(w, http.StatusNotFound, "Not Found")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func createItem(w http.ResponseWriter, r *http.Request, s *store) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeDetail(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeDetail(w, http.StatusBadRequest, "cannot read the request body")
		}
		return
	}
	// Like FastAPI, only a JSON content type is read as JSON.
	if len(body) > 0 && !isJSON(r.Header.Get("Content-Type")) {
		writeInvalid(w, fieldError{"model_attributes_type", []any{"body"}, "Input should be a valid dictionary or object to extract fields from"})
		return
	}
	it, problems := parseItem(body)
	if len(problems) > 0 {
		writeInvalid(w, problems...)
		return
	}
	it, ok := s.add(it)
	if !ok {
		writeDetail(w, http.StatusInsufficientStorage, "item limit reached")
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

// isJSON accepts application/json and application/*+json, with or without parameters.
func isJSON(contentType string) bool {
	// A broken parameter, as in "application/json; charset", still names the type.
	t, _, err := mime.ParseMediaType(contentType)
	return (err == nil || errors.Is(err, mime.ErrInvalidMediaParameter)) && (t == "application/json" ||
		strings.HasPrefix(t, "application/") && strings.HasSuffix(t, "+json"))
}

// parseItem checks the body: name is required (1 to 100 characters), note is optional
// (at most 1000 characters). Unknown fields are ignored.
func parseItem(body []byte) (item, []fieldError) {
	at := []any{"body"}
	if len(body) == 0 {
		return item{}, []fieldError{{"missing", at, "Field required"}}
	}
	if !utf8.Valid(body) || !json.Valid(body) {
		return item{}, []fieldError{{"json_invalid", at, "JSON decode error"}}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return item{}, []fieldError{{"model_attributes_type", at, "Input should be a valid dictionary or object to extract fields from"}}
	}

	var it item
	var problems []fieldError
	check := func(field string, dst *string, required bool, maxLen int) {
		loc := []any{"body", field}
		raw, present := fields[field]
		if !present {
			if required {
				problems = append(problems, fieldError{"missing", loc, "Field required"})
			}
			return
		}
		var v *string // stays nil for a JSON null
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			problems = append(problems, fieldError{"string_type", loc, "Input should be a valid string"})
			return
		}
		switch n := utf8.RuneCountInString(*v); {
		case required && n == 0:
			problems = append(problems, fieldError{"string_too_short", loc,
				"String should have at least 1 character"})
		case n > maxLen:
			problems = append(problems, fieldError{"string_too_long", loc,
				fmt.Sprintf("String should have at most %d characters", maxLen)})
		default:
			*dst = *v
		}
	}
	check("name", &it.Name, true, 100)
	check("note", &it.Note, false, 1000)
	return it, problems
}

// itemID reads the {id} path value. It answers 422 when the value is not an integer.
func itemID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	// A number out of range is still an integer: no item has it, so the answer is 404.
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		writeInvalid(w, fieldError{"int_parsing", []any{"path", "item_id"},
			"Input should be a valid integer, unable to parse string as an integer"})
		return 0, false
	}
	return id, true
}

func writeInvalid(w http.ResponseWriter, problems ...fieldError) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"detail": problems})
}

func writeDetail(w http.ResponseWriter, code int, detail string) {
	writeJSON(w, code, map[string]string{"detail": detail})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the client is gone if this fails
}
