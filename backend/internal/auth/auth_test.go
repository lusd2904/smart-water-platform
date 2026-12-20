package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestSignWithVersionAndParse(t *testing.T) {
	s := NewSigner("unit-test-secret-key")
	tok, err := s.SignWithVersion(42, 7, "operator", 3)
	if err != nil {
		t.Fatalf("签发失败: %v", err)
	}
	cl, err := s.Parse(tok)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if cl.UserID != 42 || cl.OrgID != 7 || cl.Role != "operator" || cl.TokenVersion != 3 {
		t.Fatalf("Claims 不匹配: %+v", cl)
	}
	if len(cl.ID) != 32 {
		t.Fatalf("期望 16 字节 hex jti（长度 32），实际 %q", cl.ID)
	}

	tok2, err := s.Sign(1, 2, "admin")
	if err != nil {
		t.Fatalf("Sign 兼容调用失败: %v", err)
	}
	cl2, err := s.Parse(tok2)
	if err != nil {
		t.Fatalf("Sign 令牌解析失败: %v", err)
	}
	if cl2.TokenVersion != 0 || cl2.ID == "" {
		t.Fatalf("Sign 应生成 jti 且 tv=0，实际 tv=%d jti=%q", cl2.TokenVersion, cl2.ID)
	}
	if cl2.ID == cl.ID {
		t.Fatal("两次签发的 jti 不应相同")
	}
}

func TestParseRejectsUnexpectedAlgorithms(t *testing.T) {
	secret := "unit-test-secret-key"
	s := NewSigner(secret)
	claims := Claims{
		UserID: 1,
		OrgID:  1,
		Role:   "admin",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	// 伪造 alg=none
	noneTok, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("构造 none 令牌失败: %v", err)
	}
	if _, err := s.Parse(noneTok); err == nil {
		t.Fatal("必须拒绝 alg=none 令牌")
	}

	// 伪造 alg=HS512
	hs512Tok, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("构造 HS512 令牌失败: %v", err)
	}
	if _, err := s.Parse(hs512Tok); err == nil {
		t.Fatal("必须拒绝 alg=HS512 令牌")
	}
}

func TestHashErrAndCheck(t *testing.T) {
	h, err := HashErr("ValidPass#2026")
	if err != nil {
		t.Fatalf("正常口令 HashErr 不应失败: %v", err)
	}
	if !Check(h, "ValidPass#2026") {
		t.Fatal("正确口令校验应通过")
	}
	if Check(h, "WrongPass") {
		t.Fatal("错误口令校验应失败")
	}

	longPwd := strings.Repeat("a", 73)
	if _, err := HashErr(longPwd); err == nil {
		t.Fatal("超过 72 字节口令应返回 bcrypt 错误")
	}
	if got := Hash(longPwd); got != "" {
		t.Fatalf("超长口令 Hash() 应返回空字符串，实际长度 %d", len(got))
	}
}
