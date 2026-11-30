// Package playback 提供播放地址的签名签发与校验。
package playback

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrExpired 表示播放地址已过期。
	ErrExpired = errors.New("play url expired")
	// ErrInvalidSignature 表示签名不匹配。
	ErrInvalidSignature = errors.New("invalid play signature")
)

// Signer 用 HMAC-SHA256 对「分集 ID + 过期时间戳」签名，防止篡改参数重放。
type Signer struct {
	secret []byte
	ttl    time.Duration
}

// NewSigner 创建签名器。
func NewSigner(secret string, ttl time.Duration) *Signer {
	return &Signer{secret: []byte(secret), ttl: ttl}
}

// Expiry 返回从 now 起算的过期时间戳（Unix 秒）。
func (s *Signer) Expiry(now time.Time) int64 {
	return now.Add(s.ttl).Unix()
}

// Sign 生成签名，消息格式为 "<episode_id>:<expires>"。
func (s *Signer) Sign(episodeID uint64, expires int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "%d:%d", episodeID, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

// Verify 校验签名与有效期；now 由调用方传入便于测试。
func (s *Signer) Verify(episodeID uint64, expires int64, signature string, now time.Time) error {
	expected := s.Sign(episodeID, expires)
	if !hmac.Equal([]byte(expected), []byte(strings.ToLower(strings.TrimSpace(signature)))) {
		return ErrInvalidSignature
	}
	if now.Unix() > expires {
		return ErrExpired
	}
	return nil
}
