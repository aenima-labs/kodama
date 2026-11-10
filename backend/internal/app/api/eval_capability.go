package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

type scopedEvalClaims struct {
	RunID string `json:"run_id"`
	Aud   string `json:"aud"`
	Exp   int64  `json:"exp"`
}

func validScopedEvalCapability(secret, token string, now time.Time) bool {
	if secret == "" || !strings.HasPrefix(token, "v1.") {
		return false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(parts[1]))
	expected := mac.Sum(nil)
	if len(signature) != len(expected) ||
		subtle.ConstantTimeCompare(signature, expected) != 1 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims scopedEvalClaims
	if json.Unmarshal(payload, &claims) != nil {
		return false
	}
	return claims.RunID != "" && claims.Aud == "kodama-api" && claims.Exp >= now.Unix()
}
