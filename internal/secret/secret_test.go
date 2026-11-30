package secret

import (
	"encoding/base64"
	"testing"
)

func TestEncryptDecryptRoundtrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	plain := "sk-secret-token-123"

	enc, err := Encrypt(plain, key)
	if err != nil {
		t.Fatalf("Encrypt 失败: %v", err)
	}
	if enc == plain {
		t.Fatal("加密后不应等于明文")
	}

	got, err := Decrypt(enc, key)
	if err != nil {
		t.Fatalf("Decrypt 失败: %v", err)
	}
	if got != plain {
		t.Fatalf("往返不匹配: got %q want %q", got, plain)
	}
}

func TestEncryptNilKeyIsPlain(t *testing.T) {
	got, err := Encrypt("abc", nil)
	if err != nil {
		t.Fatalf("nil key 不应报错: %v", err)
	}
	if got != "abc" {
		t.Fatalf("nil key 应明文返回，got %q", got)
	}
}

func TestDecryptPlainPassthrough(t *testing.T) {
	got, err := Decrypt("plain-token", nil)
	if err != nil {
		t.Fatalf("明文应原样返回: %v", err)
	}
	if got != "plain-token" {
		t.Fatalf("got %q", got)
	}
}

func TestDecryptCipherWithoutKeyFails(t *testing.T) {
	key := make([]byte, 32)
	enc, _ := Encrypt("secret", key)
	if _, err := Decrypt(enc, nil); err == nil {
		t.Fatal("密文无密钥时应报错")
	}
}

func TestKeyFromEnv_Base64(t *testing.T) {
	key := make([]byte, 32)
	b64 := base64.StdEncoding.EncodeToString(key)
	t.Setenv("RSI_SECRET_KEY", b64)
	got := KeyFromEnv()
	if len(got) != 32 {
		t.Fatalf("应解析出 32 字节密钥，got len=%d", len(got))
	}
}

func TestKeyFromEnv_Unset(t *testing.T) {
	t.Setenv("RSI_SECRET_KEY", "")
	if got := KeyFromEnv(); got != nil {
		t.Fatalf("未设置应返回 nil，got %v", got)
	}
}
