// Package auth 提供账号注册登录、JWT 与鉴权中间件。
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	jwtAlgorithm = "HS256"
	jwtType      = "JWT"
	jwtIssuer    = "dramahub"
)

// ErrInvalidToken 表示 token 格式、签名或声明不合法（含已过期）。
var ErrInvalidToken = errors.New("invalid token")

// Tokenizer 负责签发与校验 HS256 JWT。
// 选择手写实现而非引入第三方库：只依赖标准库，算法与声明面最小，
// 同时明确固定 alg=HS256，避免算法混淆。
type Tokenizer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewTokenizer 创建 token 管理器。
func NewTokenizer(secret string, ttl time.Duration) *Tokenizer {
	return &Tokenizer{
		secret: []byte(secret),
		ttl:    ttl,
		now:    time.Now,
	}
}

type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type tokenClaims struct {
	Subject   string `json:"sub"`
	Issuer    string `json:"iss"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// Issue 为账号签发 token，并返回过期时间。
func (t *Tokenizer) Issue(accountID uint64) (string, time.Time, error) {
	now := t.now()
	expiresAt := now.Add(t.ttl)

	header, err := json.Marshal(tokenHeader{Alg: jwtAlgorithm, Typ: jwtType})
	if err != nil {
		return "", time.Time{}, err
	}
	claims, err := json.Marshal(tokenClaims{
		Subject:   strconv.FormatUint(accountID, 10),
		Issuer:    jwtIssuer,
		IssuedAt:  now.Unix(),
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		return "", time.Time{}, err
	}

	signingInput := encodeSegment(header) + "." + encodeSegment(claims)
	signature := t.sign(signingInput)
	return signingInput + "." + encodeSegment(signature), expiresAt, nil
}

// Parse 校验 token 并返回账号 ID。
func (t *Tokenizer) Parse(token string) (uint64, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0, ErrInvalidToken
	}

	headerBytes, err := decodeSegment(parts[0])
	if err != nil {
		return 0, ErrInvalidToken
	}
	var header tokenHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return 0, ErrInvalidToken
	}
	if header.Alg != jwtAlgorithm || header.Typ != jwtType {
		return 0, ErrInvalidToken
	}

	signature, err := decodeSegment(parts[2])
	if err != nil {
		return 0, ErrInvalidToken
	}
	expected := t.sign(parts[0] + "." + parts[1])
	if !hmac.Equal(signature, expected) {
		return 0, ErrInvalidToken
	}

	claimsBytes, err := decodeSegment(parts[1])
	if err != nil {
		return 0, ErrInvalidToken
	}
	var claims tokenClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return 0, ErrInvalidToken
	}
	if claims.Issuer != jwtIssuer || claims.ExpiresAt <= t.now().Unix() {
		return 0, ErrInvalidToken
	}
	accountID, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil || accountID == 0 {
		return 0, ErrInvalidToken
	}
	return accountID, nil
}

func (t *Tokenizer) sign(input string) []byte {
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(input))
	return mac.Sum(nil)
}

func encodeSegment(raw []byte) string {
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeSegment(segment string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(segment)
}
