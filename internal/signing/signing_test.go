package signing

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Vectors from github.com/standard-webhooks/standard-webhooks libraries/go/webhook_test.go.
const (
	specSecret    = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	specMsgID     = "msg_p5jXN8AQM9LWM0D4loKWxJek"
	specPayload   = `{"test": 2432232314}`
	specTimestamp = 1614265330
	specSignature = "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="
)

func TestSpecVector(t *testing.T) {
	key, err := DecodeSecret(specSecret)
	if err != nil {
		t.Fatal(err)
	}
	got := Sign(key, specMsgID, time.Unix(specTimestamp, 0), []byte(specPayload))
	if got != specSignature {
		t.Fatalf("signature %s != spec %s", got, specSignature)
	}
}

func TestVerifyCases(t *testing.T) {
	key, _ := DecodeSecret(specSecret)
	now := time.Unix(time.Now().Unix(), 0) // webhook-timestamp has 1 s resolution
	body := []byte(specPayload)
	valid := func(ts time.Time) (string, string) {
		return itoa(ts), Sign(key, specMsgID, ts, body)
	}
	tsNow, sigNow := valid(now)
	tsEdge, sigEdge := valid(now.Add(-DefaultTolerance))
	tsOld, sigOld := valid(now.Add(-DefaultTolerance - time.Second))
	tsFuture, sigFuture := valid(now.Add(DefaultTolerance + time.Second))

	cases := []struct {
		name    string
		id, ts  string
		sig     string
		body    []byte
		wantErr error
	}{
		{"valid", specMsgID, tsNow, sigNow, body, nil},
		{"valid at tolerance edge", specMsgID, tsEdge, sigEdge, body, nil},
		{"too old", specMsgID, tsOld, sigOld, body, ErrTooOld},
		{"too new", specMsgID, tsFuture, sigFuture, body, ErrTooNew},
		{"wrong signature", specMsgID, tsNow, "v1,Ceo5qEr07ixe2NLpvHk3FH9bwy/WavXrAFQ/9tdO6mc=", body, ErrNoMatch},
		{"empty signature", specMsgID, tsNow, "v1,", body, ErrNoMatch},
		{"one valid among many", specMsgID, tsNow, "v1,Ceo5qEr07ixe2NLpvHk3FH9bwy/WavXrAFQ/9tdO6mc= " + sigNow + " v1,Ceo5qEr07ixe2NLpvHk3FH9bwy/WavXrAFQ/9tdO6mc=", body, nil},
		{"garbage then valid", specMsgID, tsNow, ",,, v1,not,base64  " + sigNow, body, nil},
		{"wrong version prefix", specMsgID, tsNow, strings.Replace(sigNow, "v1,", "v2,", 1), body, ErrNoMatch},
		{"tampered body", specMsgID, tsNow, sigNow, []byte(`{"test": 1}`), ErrNoMatch},
		{"tampered id", "msg_other", tsNow, sigNow, body, ErrNoMatch},
		{"missing id", "", tsNow, sigNow, body, ErrMissingHeader},
		{"bad timestamp", specMsgID, "abc", sigNow, body, ErrBadTimestamp},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Verify(key, c.id, c.ts, c.sig, c.body, now, DefaultTolerance)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("got %v want %v", err, c.wantErr)
			}
		})
	}
}

func TestRotationSignsWithBothSecrets(t *testing.T) {
	newS, _ := NewSecret()
	oldS, _ := NewSecret()
	kn, _ := DecodeSecret(newS)
	ko, _ := DecodeSecret(oldS)
	ts := time.Now()
	header := SignAll([][]byte{kn, ko}, "msg_1", ts, []byte("{}"))
	if len(strings.Split(header, " ")) != 2 {
		t.Fatalf("want two signatures, got %q", header)
	}
	for _, k := range [][]byte{kn, ko} {
		if err := Verify(k, "msg_1", itoa(ts), header, []byte("{}"), ts, DefaultTolerance); err != nil {
			t.Fatalf("receiver holding either secret must verify: %v", err)
		}
	}
}

func TestNewSecretFormat(t *testing.T) {
	s, err := NewSecret()
	if err != nil || !strings.HasPrefix(s, SecretPrefix) {
		t.Fatalf("bad secret %q", s)
	}
	if k, err := DecodeSecret(s); err != nil || len(k) != 24 {
		t.Fatalf("decode: %v len=%d", err, len(k))
	}
	if _, err := DecodeSecret("whsec_!!!"); err == nil {
		t.Fatal("invalid secret accepted")
	}
}

func BenchmarkSign(b *testing.B) {
	key, _ := DecodeSecret(specSecret)
	body := []byte(strings.Repeat(`{"invoice_id":"inv_123","amount":4999}`, 25)) // ~1 KB
	ts := time.Unix(specTimestamp, 0)
	b.ReportAllocs()
	for b.Loop() {
		_ = Sign(key, specMsgID, ts, body)
	}
}

func itoa(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }
