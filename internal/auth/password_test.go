package auth

import (
	"strings"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

func TestHashPassword_WhenRoundTrip_ExpectVerified(t *testing.T) {
	encoded, err := HashPassword("Sup3rSecret!2026")
	if err != nil {
		t.Fatalf("生成哈希失败: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$") {
		t.Fatalf("哈希格式应以 $argon2id$ 开头，实际 %s", encoded)
	}
	matched, err := VerifyPassword(encoded, "Sup3rSecret!2026")
	if err != nil {
		t.Fatalf("校验密码失败: %v", err)
	}
	if !matched {
		t.Fatal("正确密码应当校验通过")
	}
}

func TestVerifyPassword_WhenWrongPassword_ExpectFalse(t *testing.T) {
	encoded, err := HashPassword("Sup3rSecret!2026")
	if err != nil {
		t.Fatalf("生成哈希失败: %v", err)
	}
	matched, err := VerifyPassword(encoded, "Sup3rSecret!2027")
	if err != nil {
		t.Fatalf("校验密码不应报错: %v", err)
	}
	if matched {
		t.Fatal("错误密码不应校验通过")
	}
}

func TestVerifyPassword_WhenMalformedHash_ExpectError(t *testing.T) {
	if _, err := VerifyPassword("not-a-hash", "whatever"); err == nil {
		t.Fatal("非法哈希应当报错")
	}
}

func TestVerifyPassword_WhenHashEmpty_ExpectFalse(t *testing.T) {
	matched, err := VerifyPassword("", "whatever")
	if err != nil {
		t.Fatalf("空哈希不应报错: %v", err)
	}
	if matched {
		t.Fatal("空哈希不应校验通过")
	}
}

func TestValidateUsername_WhenInvalid_ExpectError(t *testing.T) {
	cases := []string{"ab", "管理员", "admin name", strings.Repeat("a", 33)}
	for _, input := range cases {
		if err := ValidateUsername(input); err == nil {
			t.Fatalf("非法账号 %q 应被拒绝", input)
		}
	}
	if err := ValidateUsername("game_admin-01"); err != nil {
		t.Fatalf("合法账号不应被拒绝: %v", err)
	}
}

func TestValidatePassword_WhenTooShort_ExpectError(t *testing.T) {
	err := ValidatePassword("admin", "short")
	if err == nil {
		t.Fatal("过短密码应被拒绝")
	}
	if !apperr.Is(err, apperr.CodeValidationFailed) {
		t.Fatalf("错误码应为 VALIDATION_FAILED，实际 %s", apperr.Code(err))
	}
}

func TestValidatePassword_WhenContainsUsername_ExpectOK(t *testing.T) {
	if err := ValidatePassword("zombie", "Zombie12345"); err != nil {
		t.Fatalf("包含账号名但复杂度足够的密码不应被拒绝: %v", err)
	}
}

func TestValidatePassword_WhenLowComplexity_ExpectError(t *testing.T) {
	if err := ValidatePassword("admin", "password"); err == nil {
		t.Fatal("只有小写字母的口令应被拒绝")
	}
}

func TestValidatePassword_WhenExactlyMinLength_ExpectOK(t *testing.T) {
	if err := ValidatePassword("admin", "Abc12345"); err != nil {
		t.Fatalf("8 位且包含三类字符的密码应通过: %v", err)
	}
}

func TestValidatePassword_WhenTooLong_ExpectError(t *testing.T) {
	if err := ValidatePassword("admin", strings.Repeat("a", maxPasswordLen+1)); err == nil {
		t.Fatal("超长密码应被拒绝")
	}
}

func TestValidatePassword_WhenStrong_ExpectOK(t *testing.T) {
	if err := ValidatePassword("admin", "Sup3rSecret!2026"); err != nil {
		t.Fatalf("强密码不应被拒绝: %v", err)
	}
}
