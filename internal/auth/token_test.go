package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func newTestKey() []byte {
	key := make([]byte, keySize)
	for i := range key {
		key[i] = byte(i)
	}
	return key
}

func TestSignerIssueAndVerify(t *testing.T) {
	s, err := NewSigner(newTestKey(), time.Hour)
	if err != nil {
		t.Fatalf("NewSigner 失败: %v", err)
	}
	token, exp, err := s.Issue("usr_1", "organization_admin", "org_1")
	if err != nil {
		t.Fatalf("Issue 失败: %v", err)
	}
	if token == "" {
		t.Fatal("token 不应为空")
	}
	if !exp.After(time.Now()) {
		t.Fatalf("过期时间应晚于当前时间，实际 %v", exp)
	}
	if parts := strings.Split(token, "."); len(parts) != 2 {
		t.Fatalf("token 应为两段，实际 %d 段", len(parts))
	}
	claims, err := s.Verify(token)
	if err != nil {
		t.Fatalf("Verify 失败: %v", err)
	}
	if claims.Sub != "usr_1" || claims.Role != "organization_admin" || claims.Org != "org_1" {
		t.Fatalf("claims 不匹配: %+v", claims)
	}
	if claims.Iat == 0 || claims.Exp <= claims.Iat {
		t.Fatalf("iat/exp 非法: %+v", claims)
	}
}

func TestSignerRejectsTamperedToken(t *testing.T) {
	s, _ := NewSigner(newTestKey(), time.Hour)
	token, _, _ := s.Issue("usr_1", "viewer", "org_1")

	parts := strings.Split(token, ".")
	// 篡改载荷段（把 user 换成 admin），签名不变。
	parts[0] = "eyJzdWIiOiJ1c3JfYWRtaW4iLCJyb2xlIjoib3JnYW5pemF0aW9uX2FkbWluIn0"
	tampered := strings.Join(parts, ".")
	if _, err := s.Verify(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("篡改 token 应返回 ErrInvalidToken，实际 %v", err)
	}
}

func TestSignerRejectsWrongKey(t *testing.T) {
	s1, _ := NewSigner(newTestKey(), time.Hour)
	other := make([]byte, keySize)
	other[0] = 0xFF
	s2, _ := NewSigner(other, time.Hour)

	token, _, _ := s1.Issue("usr_1", "viewer", "org_1")
	if _, err := s2.Verify(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("不同密钥校验应返回 ErrInvalidToken，实际 %v", err)
	}
}

func TestSignerRejectsExpiredToken(t *testing.T) {
	s, _ := NewSigner(newTestKey(), time.Hour)
	now := time.Now().UTC()
	payload, _ := json.Marshal(Claims{
		Sub: "usr_1", Role: "viewer", Org: "org_1",
		Iat: now.Add(-2 * time.Hour).Unix(),
		Exp: now.Add(-time.Hour).Unix(),
	})
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(s.sign(payload))
	if _, err := s.Verify(token); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("过期 token 应返回 ErrExpiredToken，实际 %v", err)
	}
}

func TestSignerRejectsMalformedToken(t *testing.T) {
	s, _ := NewSigner(newTestKey(), time.Hour)
	for _, bad := range []string{"", "only-one-segment", "a.b.c", "!!!.!!!"} {
		if _, err := s.Verify(bad); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("非法 token %q 应返回 ErrInvalidToken，实际 %v", bad, err)
		}
	}
}

func TestNewSignerRejectsBadKeySize(t *testing.T) {
	if _, err := NewSigner([]byte("short"), time.Hour); err == nil {
		t.Fatal("非 32 字节密钥应返回错误")
	}
}

func TestDeriveKeyIsStable(t *testing.T) {
	key := newTestKey()
	a := deriveKey(key)
	b := deriveKey(key)
	if string(a) != string(b) {
		t.Fatal("域分离派生应确定性")
	}
	if string(a) == string(key) {
		t.Fatal("派生密钥不应等于原始密钥（域分离）")
	}
}
