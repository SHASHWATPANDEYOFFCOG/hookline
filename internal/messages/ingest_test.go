package messages

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestCanonicalize(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"b":1,"a":2}`, `{"a":2,"b":1}`},
		{"{ \"a\" : [ 1 , 2 ] }", `{"a":[1,2]}`},
		{`{"n":12345678901234567890}`, `{"n":12345678901234567890}`}, // no float rounding
		{`{"x":"<&>"}`, `{"x":"<&>"}`},                               // no HTML escaping
		{`{"z":{"y":1,"x":2}}`, `{"z":{"x":2,"y":1}}`},               // nested keys sorted
	}
	for _, c := range cases {
		got, err := Canonicalize(json.RawMessage(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("Canonicalize(%s) = %s, %v; want %s", c.in, got, err, c.want)
		}
	}
	if _, err := Canonicalize(json.RawMessage(`{bad`)); err == nil {
		t.Error("invalid JSON accepted")
	}
}

func TestRequestHash(t *testing.T) {
	app := uuid.New()
	h1, _ := RequestHash(app, "invoice.paid", json.RawMessage(`{"amount":4999,"currency":"INR"}`))
	h2, _ := RequestHash(app, "invoice.paid", json.RawMessage("{ \"currency\":\"INR\", \"amount\":4999 }"))
	if !bytes.Equal(h1, h2) {
		t.Fatal("key order / whitespace must not change the hash")
	}
	h3, _ := RequestHash(app, "invoice.paid", json.RawMessage(`{"amount":5000,"currency":"INR"}`))
	h4, _ := RequestHash(uuid.New(), "invoice.paid", json.RawMessage(`{"amount":4999,"currency":"INR"}`))
	h5, _ := RequestHash(app, "invoice.void", json.RawMessage(`{"amount":4999,"currency":"INR"}`))
	h6, _ := RequestHash(app, "invoice.paid", json.RawMessage(`{"amount":4999.0,"currency":"INR"}`))
	for i, h := range [][]byte{h3, h4, h5, h6} {
		if bytes.Equal(h1, h) {
			t.Errorf("case %d: different request produced the same hash", i)
		}
	}
	if len(h1) != 32 {
		t.Fatalf("want SHA-256, got %d bytes", len(h1))
	}
}
