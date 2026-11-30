// Package secret 提供敏感字段（如模型 auth_token）的加密存储（DEC-009 §9.4 敏感数据处理策略）。
//
// 使用 AES-256-GCM。密钥来自环境变量 RSI_SECRET_KEY（hex 或 base64 编码的 32 字节）：
//   - 设置了密钥：明文加密为 "enc:v1:<base64>" 存储；
//   - 未设置密钥：原样明文存储（向后兼容 / 开发便利，上层应记录警告）。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
)

const prefix = "enc:v1:"

// KeyFromEnv 从 RSI_SECRET_KEY 读取 32 字节密钥（hex 或 base64 编码）；未设置或非法返回 nil。
func KeyFromEnv() []byte {
	v := strings.TrimSpace(os.Getenv("RSI_SECRET_KEY"))
	if v == "" {
		return nil
	}
	if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
		return b
	}
	if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b
	}
	return nil
}

// Encrypt 加密明文。key 为 nil 时返回原样（明文，不加密）。
func Encrypt(plain string, key []byte) (string, error) {
	if key == nil {
		return plain, nil
	}
	if len(key) != 32 {
		return "", errors.New("secret: 密钥长度必须为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(ct), nil
}

// Decrypt 解密存储值。无前缀（明文）时原样返回；有前缀但密钥无效时返回错误。
func Decrypt(stored string, key []byte) (string, error) {
	if !strings.HasPrefix(stored, prefix) {
		return stored, nil
	}
	if key == nil || len(key) != 32 {
		return "", errors.New("secret: 存在密文但未提供有效密钥（RSI_SECRET_KEY）")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ns := gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("secret: 密文损坏")
	}
	plain, err := gcm.Open(nil, raw[:ns], raw[ns:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
