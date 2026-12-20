// Package auth JWT 签发与校验
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Claims struct {
	UserID       uint   `json:"uid"`
	OrgID        uint   `json:"oid"`
	Role         string `json:"role"`
	TokenVersion uint   `json:"tv,omitempty"`
	jwt.RegisteredClaims
}

type Signer struct{ secret []byte }

func NewSigner(s string) *Signer { return &Signer{secret: []byte(s)} }

func (s *Signer) Sign(uid, oid uint, role string) (string, error) {
	return s.SignWithVersion(uid, oid, role, 0)
}

// SignWithVersion 签发包含随机 jti 与令牌版本号的 HS256 JWT。
func (s *Signer) SignWithVersion(uid, oid uint, role string, tv uint) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("生成令牌标识 jti 失败: %w", err)
	}
	now := time.Now()
	c := Claims{
		UserID:       uid,
		OrgID:        oid,
		Role:         role,
		TokenVersion: tv,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        hex.EncodeToString(raw[:]),
			ExpiresAt: jwt.NewNumericDate(now.Add(12 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.secret)
}

func (s *Signer) Parse(tok string) (*Claims, error) {
	c := &Claims{}
	t, err := jwt.ParseWithClaims(tok, c, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.secret, nil
	})
	if err != nil {
		return c, err
	}
	if !t.Valid {
		return c, fmt.Errorf("令牌无效")
	}
	return c, nil
}

// HashErr 生成 bcrypt 口令哈希并返回错误。
func HashErr(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func Hash(p string) string {
	h, err := HashErr(p)
	if err != nil {
		return ""
	}
	return h
}

func Check(hash, p string) bool { return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil }
