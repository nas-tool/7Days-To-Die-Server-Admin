package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"golang.org/x/crypto/argon2"
)

const (
	argonMemoryKiB   = 64 * 1024
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLength  = 16
	argonKeyLength   = 32
	minPasswordLen   = 8
	maxPasswordLen   = 128
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

var passwordClasses = []*regexp.Regexp{
	regexp.MustCompile(`[a-z]`),
	regexp.MustCompile(`[A-Z]`),
	regexp.MustCompile(`[0-9]`),
	regexp.MustCompile(`[^a-zA-Z0-9]`),
}

func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "生成密码盐失败", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemoryKiB, argonParallelism, argonKeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoryKiB, argonIterations, argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func VerifyPassword(encoded, password string) (bool, error) {
	if encoded == "" {
		return false, nil
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, apperr.New(apperr.CodeInternal, "密码哈希格式不合法")
	}
	var (
		version     int
		memory      uint32
		iterations  uint32
		parallelism uint8
	)
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "解析密码版本失败", err)
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "解析密码参数失败", err)
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "解析密码盐失败", err)
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "解析密码摘要失败", err)
	}
	actual := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

func ValidateUsername(username string) error {
	if !usernamePattern.MatchString(username) {
		return apperr.New(apperr.CodeValidationFailed, "账号格式不合法").WithField("username", "3-32 位，仅允许字母、数字、下划线、点、短横线")
	}
	return nil
}

func ValidatePassword(username, password string) error {
	if len(password) < minPasswordLen {
		return apperr.New(apperr.CodeValidationFailed, "密码长度不足").WithField("password", fmt.Sprintf("至少 %d 位", minPasswordLen))
	}
	if len(password) > maxPasswordLen {
		return apperr.New(apperr.CodeValidationFailed, "密码长度超限").WithField("password", fmt.Sprintf("最多 %d 位", maxPasswordLen))
	}
	classes := 0
	for _, pattern := range passwordClasses {
		if pattern.MatchString(password) {
			classes++
		}
	}
	if classes < 3 {
		return apperr.New(apperr.CodeValidationFailed, "密码复杂度不足").WithField("password", "至少包含大写字母、小写字母、数字、特殊字符中的 3 类")
	}
	return nil
}
