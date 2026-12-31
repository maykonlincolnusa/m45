package platform

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := []struct {
		name, contentType, body string
		want                    int // 0: accepted
	}{
		{"válido", "application/json", `{"name":"a"}`, 0},
		{"válido com charset", "application/json; charset=utf-8", ` {"name":"a"} `, 0},
		{"formulário", "application/x-www-form-urlencoded", `name=a`, http.StatusUnsupportedMediaType},
		{"sem tipo", "", `{"name":"a"}`, http.StatusUnsupportedMediaType},
		{"campo desconhecido", "application/json", `{"name":"a","admin":true}`, http.StatusBadRequest},
		{"outro tipo", "application/json", `{"name":1}`, http.StatusBadRequest},
		{"lista", "application/json", `[]`, http.StatusBadRequest},
		{"dois objetos", "application/json", `{"name":"a"}{"name":"b"}`, http.StatusBadRequest},
		{"vazio", "application/json", ``, http.StatusBadRequest},
		{"não é UTF-8", "application/json", "{\"name\":\"\xff\"}", http.StatusBadRequest},
		{"grande demais", "application/json", `{"name":"` + strings.Repeat("a", MaxBody) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body))
		r.Header.Set("Content-Type", c.contentType)
		w := httptest.NewRecorder()
		var out body
		ok := ReadJSON(w, r, &out)
		if ok != (c.want == 0) || !ok && w.Code != c.want {
			t.Errorf("%s: aceito=%v, %d %s", c.name, ok, w.Code, w.Body)
		}
	}
}

func TestText(t *testing.T) {
	if s, err := Text("  Leitor parado às 14h.\nÇ ok  ", 10, 500, "a justificativa"); err != nil || s != "Leitor parado às 14h.\nÇ ok" {
		t.Errorf("%q, %v", s, err)
	}
	for name, s := range map[string]string{
		"curto":              "ok",
		"só espaços":         strings.Repeat(" ", 30),
		"longo":              strings.Repeat("á", 501),
		"NUL":                "justificativa\x00 longa",
		"escape":             "justificativa \x1b[2J longa",
		"direção trocada":    "justificativa \u202e longa",
		"separador de linha": "justificativa \u2028 longa",
	} {
		if _, err := Text(s, 10, 500, "a justificativa"); err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
}

func TestPrintable(t *testing.T) {
	if got := Printable([]byte("a\x00b\x1b[0m\xffç"), 100); got != "a?b?[0m?ç" {
		t.Errorf("%q", got)
	}
	if got := Printable([]byte(strings.Repeat("ç", 10)), 5); got != "çç" {
		t.Errorf("corte no meio do caractere: %q", got)
	}
}
