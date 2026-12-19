// Package fernet 은 Python cryptography 의 Fernet 이다 (workspace 의 VCS 제공자 비밀값, WS_ENCRYPTION_KEY).
// 토큰 = base64url(0x80 ‖ 시각(8바이트) ‖ IV(16) ‖ AES-128-CBC 암호문(PKCS7) ‖ HMAC-SHA256(앞 전부)).
// 키 = base64url(서명 키 16바이트 ‖ 암호 키 16바이트). 만료(TTL)는 보지 않는다 (Python 도 쓰지 않는다).
package fernet

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"
)

// ErrInvalidToken 은 Python 의 InvalidToken 이다 (형식·서명·패딩이 틀림).
var ErrInvalidToken = errors.New("invalid fernet token")

// Key 는 해독한 키다.
type Key struct{ sign, crypt []byte }

// ParseKey 는 base64url 키를 읽는다 (32바이트여야 한다).
func ParseKey(s string) (Key, error) {
	b, err := base64.URLEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return Key{}, errors.New("Fernet key must be 32 url-safe base64-encoded bytes.")
	}
	return Key{sign: b[:16], crypt: b[16:]}, nil
}

// Encrypt 는 평문을 토큰으로 만든다 (지금 시각, 무작위 IV).
func (k Key) Encrypt(plaintext []byte) (string, error) {
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	return k.encryptFromParts(plaintext, time.Now().Unix(), iv)
}

func (k Key) encryptFromParts(plaintext []byte, ts int64, iv []byte) (string, error) {
	block, err := aes.NewCipher(k.crypt)
	if err != nil {
		return "", err
	}
	pad := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte{}, plaintext...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	msg := make([]byte, 0, 1+8+16+len(ct)+32)
	msg = append(msg, 0x80)
	msg = binary.BigEndian.AppendUint64(msg, uint64(ts))
	msg = append(append(msg, iv...), ct...)
	mac := hmac.New(sha256.New, k.sign)
	mac.Write(msg)
	return base64.URLEncoding.EncodeToString(mac.Sum(msg)), nil
}

// Decrypt 는 토큰을 푼다. 형식·서명·패딩이 틀리면 ErrInvalidToken.
func (k Key) Decrypt(token string) ([]byte, error) {
	data, err := base64.URLEncoding.DecodeString(token)
	if err != nil || len(data) < 1+8+16+32 || data[0] != 0x80 {
		return nil, ErrInvalidToken
	}
	msg, sum := data[:len(data)-32], data[len(data)-32:]
	mac := hmac.New(sha256.New, k.sign)
	mac.Write(msg)
	if !hmac.Equal(mac.Sum(nil), sum) {
		return nil, ErrInvalidToken
	}
	iv, ct := msg[9:25], msg[25:]
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, ErrInvalidToken
	}
	block, err := aes.NewCipher(k.crypt)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ct)
	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || !bytes.Equal(out[len(out)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, ErrInvalidToken
	}
	return out[:len(out)-pad], nil
}
