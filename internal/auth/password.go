package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordLen = 8
	// bcrypt 只使用前 72 字节，超出部分会被忽略，因此在入口直接拒绝。
	maxPasswordLen = 72
)

var emailPattern = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)

// NormalizeEmail 去空白并转小写，同时校验格式。
func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if len(email) == 0 || len(email) > 254 || !emailPattern.MatchString(email) {
		return "", errors.New("邮箱格式不合法")
	}
	return email, nil
}

// ValidatePassword 校验密码强度：8-72 字节，且同时包含字母与数字。
func ValidatePassword(password string) error {
	if len(password) < minPasswordLen || len(password) > maxPasswordLen {
		return fmt.Errorf("密码长度需在 %d-%d 个字符之间", minPasswordLen, maxPasswordLen)
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return errors.New("密码需同时包含字母和数字")
	}
	return nil
}

// HashPassword 使用 bcrypt（默认 cost=10）生成慢哈希。
// 选择 bcrypt：自带随机盐、抗 GPU 暴力破解，且 Go 标准扩展库即可用。
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// VerifyPassword 校验明文密码与 bcrypt 哈希是否匹配。
func VerifyPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// NewDataKey 生成账号内部数据键，形如 acct-<32 位十六进制>。
func NewDataKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate data key: %w", err)
	}
	return "acct-" + hex.EncodeToString(buf), nil
}
