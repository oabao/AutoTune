// Package auth 提供前端登录所需的 HMAC-SHA256 无状态签名 token 能力。
//
// token 格式：base64url(payload_json) "." base64url(HMAC-SHA256(derivedKey, payload_json))。
// 不引入 JWT 库；签名密钥通过域分离派生自 RSI_SECRET_KEY（32 字节），
// 避免与 AES-256-GCM 加密密钥语义混淆。
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"rsi-platform/internal/secret"
)

const (
	// domainLabel 是域分离标签，用于从加密密钥派生签名密钥。
	domainLabel = "rsi-login-token-v1"
	// DefaultTTL 是 token 默认有效期（24 小时）。
	DefaultTTL = 24 * time.Hour
	// keySize 是签名/加密密钥要求的字节数。
	keySize = 32
)

// 常见校验错误，调用方（中间件）据此统一映射为 401。
var (
	// ErrInvalidToken 表示 token 格式非法、签名不匹配或载荷无法解析。
	ErrInvalidToken = errors.New("auth: invalid token")
	// ErrExpiredToken 表示 token 已过期。
	ErrExpiredToken = errors.New("auth: token expired")
)

// Claims 是 token 载荷（无状态，含用户身份与授权上下文）。
type Claims struct {
	Sub  string `json:"sub"`  // 用户 ID
	Role string `json:"role"` // 登录解析出的角色
	Org  string `json:"org"`  // 组织 ID
	Iat  int64  `json:"iat"`  // 签发时间（Unix 秒，UTC）
	Exp  int64  `json:"exp"`  // 过期时间（Unix 秒，UTC）
}

// Signer 负责签发与校验签名 token。
type Signer struct {
	key []byte        // 域分离后的 HMAC 密钥
	ttl time.Duration // token 有效期
}

// NewSigner 构造签名器。key 必须为 32 字节；ttl<=0 时回退 DefaultTTL。
func NewSigner(key []byte, ttl time.Duration) (*Signer, error) {
	if len(key) != keySize {
		return nil, errors.New("auth: 签名密钥长度必须为 32 字节")
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Signer{key: deriveKey(key), ttl: ttl}, nil
}

// SignerFromEnv 从 RSI_SECRET_KEY 构造签名器。
//
//   - 已设置合法密钥：正常派生签名密钥。
//   - 未设置：dev 场景生成一次性随机密钥并打高亮告警（重启后所有登录态失效）。
//   - RSI_ENV=production 且未设置：启动即 log.Fatal（生产强制要求设置密钥）。
func SignerFromEnv(ttl time.Duration) *Signer {
	key := secret.KeyFromEnv()
	if key == nil {
		if strings.EqualFold(os.Getenv("RSI_ENV"), "production") {
			log.Fatalf("auth: RSI_ENV=production 必须设置 RSI_SECRET_KEY（32 字节 hex/base64）")
		}
		key = make([]byte, keySize)
		if _, err := rand.Read(key); err != nil {
			// crypto/rand 不可用的极端场景，退化为固定值以保证进程可启动。
			copy(key, []byte("rsi-insecure-random-fallback-key"))
		}
		log.Printf("警告：未设置 RSI_SECRET_KEY，登录 token 使用一次性随机密钥（重启后所有登录态失效）")
	}
	s, err := NewSigner(key, ttl)
	if err != nil {
		log.Fatalf("auth: 构造签名器失败: %v", err)
	}
	return s
}

// deriveKey 通过 HMAC-SHA256 域分离派生签名密钥。
func deriveKey(key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(domainLabel))
	return mac.Sum(nil)
}

// ContractServices signs A1 service identities in a separate key domain. The
// role slot carries the service kind. Login tokens and service tokens cannot be
// replayed as one another, including at older routes that only require auth.
func (s *Signer) ContractServices() *Signer {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("rsi-contract-service-v1"))
	return &Signer{key: mac.Sum(nil), ttl: s.ttl}
}

// Issue 签发 token，返回 token 字符串与过期时间。
func (s *Signer) Issue(sub, role, org string) (string, time.Time, error) {
	now := time.Now().UTC()
	claims := Claims{
		Sub:  sub,
		Role: role,
		Org:  org,
		Iat:  now.Unix(),
		Exp:  now.Add(s.ttl).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	sig := s.sign(payload)
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
	return token, now.Add(s.ttl), nil
}

// Verify 校验 token 并返回载荷。签名不匹配/格式错误返回 ErrInvalidToken，过期返回 ErrExpiredToken。
func (s *Signer) Verify(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	if !hmac.Equal(sig, s.sign(payload)) {
		return nil, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, ErrInvalidToken
	}
	if claims.Sub == "" {
		return nil, ErrInvalidToken
	}
	if claims.Exp <= time.Now().Unix() {
		return nil, ErrExpiredToken
	}
	return &claims, nil
}

// sign 计算 payload 的 HMAC-SHA256 签名。
func (s *Signer) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write(payload)
	return mac.Sum(nil)
}
