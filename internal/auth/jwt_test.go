package auth

import (
	"strings"
	"testing"
	"time"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

func TestTokenizerIssueAndParse(t *testing.T) {
	fixed := time.Unix(1764576000, 0)
	tokenizer := NewTokenizer(testJWTSecret, time.Hour)
	tokenizer.now = func() time.Time { return fixed }

	token, expiresAt, err := tokenizer.Issue(42)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if len(strings.Split(token, ".")) != 3 {
		t.Fatalf("token = %q, want 3 segments", token)
	}
	if want := fixed.Add(time.Hour); !expiresAt.Equal(want) {
		t.Errorf("expiresAt = %v, want %v", expiresAt, want)
	}

	accountID, err := tokenizer.Parse(token)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if accountID != 42 {
		t.Errorf("accountID = %d, want 42", accountID)
	}
}

func TestTokenizerRejectsInvalidTokens(t *testing.T) {
	fixed := time.Unix(1764576000, 0)
	tokenizer := NewTokenizer(testJWTSecret, time.Hour)
	tokenizer.now = func() time.Time { return fixed }
	valid, _, err := tokenizer.Issue(7)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	other := NewTokenizer("ffffffffffffffffffffffffffffffff", time.Hour)
	other.now = func() time.Time { return fixed }
	foreign, _, err := other.Issue(7)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}

	parts := strings.Split(valid, ".")
	tampered := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))

	tests := []struct {
		name  string
		token string
		now   time.Time
	}{
		{name: "格式错误", token: "not-a-token", now: fixed},
		{name: "签名被篡改", token: tampered, now: fixed},
		{name: "其他密钥签发", token: foreign, now: fixed},
		{name: "已过期", token: valid, now: fixed.Add(2 * time.Hour)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tokenizer.now = func() time.Time { return tt.now }
			if _, err := tokenizer.Parse(tt.token); err == nil {
				t.Fatal("Parse() error = nil, want error")
			}
		})
	}
}
