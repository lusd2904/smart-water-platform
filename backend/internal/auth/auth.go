// Package auth JWT 签发与校验
package auth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Claims struct {
	UserID uint   `json:"uid"`
	OrgID  uint   `json:"oid"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

type Signer struct{ secret []byte }

func NewSigner(s string) *Signer { return &Signer{secret: []byte(s)} }

func (s *Signer) Sign(uid, oid uint, role string) (string, error) {
	c := Claims{UserID: uid, OrgID: oid, Role: role, RegisteredClaims: jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(12 * time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now())}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.secret)
}

func (s *Signer) Parse(tok string) (*Claims, error) {
	c := &Claims{}
	_, err := jwt.ParseWithClaims(tok, c, func(*jwt.Token) (any, error) { return s.secret, nil })
	return c, err
}

func Hash(p string) string {
	b, _ := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b)
}

func Check(hash, p string) bool { return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil }
