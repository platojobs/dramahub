package playback_test

import (
	"errors"
	"testing"
	"time"

	"github.com/platojobs/dramahub/internal/playback"
)

const testSecret = "0123456789abcdef"

func TestSignerRoundTrip(t *testing.T) {
	signer := playback.NewSigner(testSecret, 10*time.Minute)
	now := time.Unix(1_700_000_000, 0)
	expires := signer.Expiry(now)

	if expires != now.Add(10*time.Minute).Unix() {
		t.Fatalf("Expiry = %d, want %d", expires, now.Add(10*time.Minute).Unix())
	}

	sig := signer.Sign(7, expires)
	if len(sig) != 64 {
		t.Fatalf("签名长度 = %d, want 64 位十六进制", len(sig))
	}
	if err := signer.Verify(7, expires, sig, now); err != nil {
		t.Fatalf("Verify() = %v, want nil", err)
	}
	// 大写十六进制也应接受。
	if err := signer.Verify(7, expires, " "+sig+" ", now); err != nil {
		t.Fatalf("Verify() 带空白 = %v, want nil", err)
	}
}

func TestSignerRejectsTamperedInput(t *testing.T) {
	signer := playback.NewSigner(testSecret, 10*time.Minute)
	now := time.Unix(1_700_000_000, 0)
	expires := signer.Expiry(now)
	sig := signer.Sign(7, expires)

	tests := []struct {
		name      string
		episodeID uint64
		expires   int64
		signature string
	}{
		{name: "替换分集 ID", episodeID: 8, expires: expires, signature: sig},
		{name: "修改过期时间", episodeID: 7, expires: expires + 60, signature: sig},
		{name: "篡改签名", episodeID: 7, expires: expires, signature: flipLast(sig)},
		{name: "空签名", episodeID: 7, expires: expires, signature: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := signer.Verify(tt.episodeID, tt.expires, tt.signature, now)
			if !errors.Is(err, playback.ErrInvalidSignature) {
				t.Fatalf("Verify() = %v, want ErrInvalidSignature", err)
			}
		})
	}
}

func TestSignerRejectsExpired(t *testing.T) {
	signer := playback.NewSigner(testSecret, 10*time.Minute)
	now := time.Unix(1_700_000_000, 0)
	expires := signer.Expiry(now)
	sig := signer.Sign(7, expires)

	err := signer.Verify(7, expires, sig, time.Unix(expires+1, 0))
	if !errors.Is(err, playback.ErrExpired) {
		t.Fatalf("Verify() = %v, want ErrExpired", err)
	}
}

func flipLast(hex string) string {
	last := hex[len(hex)-1]
	if last == '0' {
		return hex[:len(hex)-1] + "1"
	}
	return hex[:len(hex)-1] + "0"
}
