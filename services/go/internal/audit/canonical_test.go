package audit

import (
	"strings"
	"testing"
)

// Examples from RFC 8785 (JSON Canonicalization Scheme), sections 3.2.2 and 3.2.3.
func TestCanonicalRFC8785Example(t *testing.T) {
	in := `{
	  "numbers": [333333333.33333329, 1E30, 4.50, 2e-3, 0.000000000000000000000000001],
	  "string": "\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"\/",
	  "literals": [null, true, false]
	}`
	want := `{"literals":[null,true,false],"numbers":[333333333.3333333,1e+30,4.5,0.002,1e-27],"string":"€$\u000f\nA'B\"\\\\\"/"}`
	got, err := CanonicalizeJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("\nobtido:   %s\nesperado: %s", got, want)
	}
}

func TestCanonicalKeyOrderIsUTF16(t *testing.T) {
	in := `{"\u20ac":"Euro Sign","\r":"Carriage Return","\ufb33":"Hebrew Letter Dalet With Dagesh","1":"One",` +
		`"\ud83d\ude00":"Emoji: Grinning Face","\u0080":"Control","\u00f6":"Latin Small Letter O With Diaeresis"}`
	got, err := CanonicalizeJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	order := []string{"Carriage Return", "One", "Control", "Latin Small Letter O With Diaeresis", "Euro Sign",
		"Emoji: Grinning Face", "Hebrew Letter Dalet With Dagesh"}
	last := -1
	for _, v := range order {
		i := strings.Index(string(got), v)
		if i <= last {
			t.Fatalf("ordem errada em %s: %q", got, v)
		}
		last = i
	}
}

func TestCanonicalNumbers(t *testing.T) {
	cases := map[string]string{
		"0": "0", "-0": "0", "1": "1", "-1": "-1", "10": "10", "8.4": "8.4", "25.0": "25", "3304557": "3304557",
		"1e21": "1e+21", "1e20": "100000000000000000000", "0.000001": "0.000001", "1e-7": "1e-7",
		"123456789012345680000": "123456789012345680000", "-2.5e-10": "-2.5e-10", "9007199254740993": "9007199254740992",
		"5e-324": "5e-324", "1.7976931348623157e308": "1.7976931348623157e+308",
	}
	for in, want := range cases {
		got, err := CanonicalizeJSON([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s: %s, esperado %s", in, got, want)
		}
	}
}

func TestCanonicalRefusesWhatIsNotIJSON(t *testing.T) {
	for name, in := range map[string]string{
		"chave repetida":   `{"a":1,"a":2}`,
		"número infinito":  `1e400`,
		"dados no fim":     `{"a":1} {"b":2}`,
		"JSON quebrado":    `{"a":`,
		"aninhado demais":  strings.Repeat("[", 100) + strings.Repeat("]", 100),
		"vírgula sobrando": `[1,]`,
	} {
		if _, err := CanonicalizeJSON([]byte(in)); err == nil {
			t.Errorf("%s: aceito", name)
		}
	}
}

func TestCanonicalIsStableUnderReformatting(t *testing.T) {
	a := `{"b": [1, 2.0, {"y": "é", "x": null}], "a": true}`
	b := "{\n  \"a\" : true,\n  \"b\" : [ 1.0, 2, { \"x\" : null, \"y\" : \"\\u00e9\" } ]\n}"
	ca, err := CanonicalizeJSON([]byte(a))
	if err != nil {
		t.Fatal(err)
	}
	cb, err := CanonicalizeJSON([]byte(b))
	if err != nil {
		t.Fatal(err)
	}
	if string(ca) != string(cb) || string(ca) != `{"a":true,"b":[1,2,{"x":null,"y":"é"}]}` {
		t.Errorf("formas diferentes: %s | %s", ca, cb)
	}
}
