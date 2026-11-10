package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestScopedEvalCapability(t *testing.T) {
	t.Parallel()
	secret := "secret"
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	token := testEvalCapability(t, secret, now.Add(time.Minute))
	if !validScopedEvalCapability(secret, token, now) {
		t.Fatal("valid capability rejected")
	}
	if validScopedEvalCapability(secret, token+"x", now) {
		t.Fatal("tampered capability accepted")
	}
	if validScopedEvalCapability(secret, token, now.Add(2*time.Minute)) {
		t.Fatal("expired capability accepted")
	}
}

func testEvalCapability(t *testing.T, secret string, expires time.Time) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"run_id": "run-1",
		"aud":    "kodama-api",
		"exp":    expires.Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(encoded))
	return "v1." + encoded + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
