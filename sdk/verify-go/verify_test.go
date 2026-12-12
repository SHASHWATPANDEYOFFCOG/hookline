package verify

import (
	"testing"
	"time"
)

// Standard Webhooks spec vector (github.com/standard-webhooks/standard-webhooks).
const (
	secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	id     = "msg_p5jXN8AQM9LWM0D4loKWxJek"
	ts     = "1614265330"
	body   = `{"test": 2432232314}`
	sig    = "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="
)

var at = time.Unix(1614265330, 0)

func TestSpecVector(t *testing.T) {
	if err := Verify([]byte(body), id, ts, sig, []string{secret}, at); err != nil {
		t.Fatal(err)
	}
}

func TestRejections(t *testing.T) {
	cases := map[string]struct {
		body, id, ts, sig string
		now               time.Time
		want              error
	}{
		"tampered body":  {`{"test": 1}`, id, ts, sig, at, ErrSignature},
		"wrong id":       {body, "msg_x", ts, sig, at, ErrSignature},
		"too old":        {body, id, ts, sig, at.Add(6 * time.Minute), ErrTimestamp},
		"too new":        {body, id, ts, sig, at.Add(-6 * time.Minute), ErrTimestamp},
		"missing header": {body, "", ts, sig, at, ErrMissingHeaders},
		"v2 prefix":      {body, id, ts, "v2,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=", at, ErrSignature},
	}
	for name, c := range cases {
		if err := Verify([]byte(c.body), c.id, c.ts, c.sig, []string{secret}, c.now); err != c.want {
			t.Errorf("%s: got %v want %v", name, err, c.want)
		}
	}
}

func TestRotation(t *testing.T) {
	other := "whsec_" + "c2Vjb25kLXNlY3JldC1rZXk="
	// The header carries both signatures; a receiver with either secret accepts.
	if err := Verify([]byte(body), id, ts, "v1,bm9wZQ== "+sig, []string{other, secret}, at); err != nil {
		t.Fatal(err)
	}
	if err := Verify([]byte(body), id, ts, sig, []string{other}, at); err != ErrSignature {
		t.Fatalf("wrong secret accepted: %v", err)
	}
}
