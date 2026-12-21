package wg

import (
	"crypto/rand"
	"encoding/base64"
	"errors"

	"golang.org/x/crypto/curve25519"
)

// GenerateKeyPair 生成 WireGuard 使用的 X25519 密钥对（base64 编码）。
func GenerateKeyPair() (priv, pub string, err error) {
	var k [32]byte
	if _, err := rand.Read(k[:]); err != nil {
		return "", "", err
	}
	clamp(k[:])
	p, err := curve25519.X25519(k[:], curve25519.Basepoint)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(k[:]), base64.StdEncoding.EncodeToString(p), nil
}

// PublicKeyOf 由 base64 私钥推导公钥。
func PublicKeyOf(priv string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(priv)
	if err != nil || len(raw) != 32 {
		return "", errors.New("无效的 WireGuard 私钥")
	}
	p, err := curve25519.X25519(raw, curve25519.Basepoint)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(p), nil
}

// GeneratePresharedKey 生成一个对称预共享密钥（base64 编码）。
func GeneratePresharedKey() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b[:]), nil
}

// clamp 按 WireGuard 约定裁剪私钥。
func clamp(k []byte) {
	k[0] &= 248
	k[31] = (k[31] & 127) | 64
}
