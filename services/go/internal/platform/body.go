package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxBody is the largest request body any internal API accepts.
const MaxBody = 64 << 10

// BadInput is a refusal of what came in; its text is safe to show.
type BadInput string

func (b BadInput) Error() string { return string(b) }

// DecodeStrict reads exactly one JSON object: valid UTF-8, no unknown field, nothing after it. The error
// never repeats the input.
func DecodeStrict(body []byte, out any) error {
	if !utf8.Valid(body) {
		return BadInput("conteúdo não é UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return BadInput("JSON inválido ou com campo desconhecido")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return BadInput("conteúdo depois do objeto JSON")
	}
	return nil
}

// ReadJSON reads the body of a request into out, or answers 4xx and returns false.
func ReadJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, "envie o corpo como application/json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			WriteError(w, http.StatusRequestEntityTooLarge, "o corpo passa de 64 KB")
			return false
		}
		WriteError(w, http.StatusBadRequest, "corpo incompleto")
		return false
	}
	if err := DecodeStrict(body, out); err != nil {
		WriteError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return true
}

// Text checks free text written by a person: size in characters, and no control character, direction
// override or line separator (terminal and log injection). Line breaks and tabs are allowed.
func Text(s string, minLen, maxLen int, name string) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < minLen || n > maxLen {
		return "", BadInput(name + " precisa ter de " + strconv.Itoa(minLen) + " a " + strconv.Itoa(maxLen) + " caracteres")
	}
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r >= '\u202a' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069' {
			return "", BadInput(name + " tem caracteres de controle")
		}
	}
	return s, nil
}

// Printable is how a refused message is kept: readable, at most maxBytes and never splitting a character.
// PostgreSQL refuses NUL in a text, and a terminal obeys escapes.
func Printable(b []byte, maxBytes int) string {
	s := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(string(b), "?"))
	if len(s) <= maxBytes {
		return s
	}
	for maxBytes > 0 && !utf8.RuneStart(s[maxBytes]) {
		maxBytes--
	}
	return s[:maxBytes]
}
