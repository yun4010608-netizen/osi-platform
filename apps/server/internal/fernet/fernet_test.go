package fernet

import (
	"encoding/hex"
	"testing"
)

// Python cryptography 가 시각·IV 를 정해 만든 토큰 (Fernet._encrypt_from_parts, 시험용 키 bytes(range(32))).
var vectors = []struct {
	plaintext string
	ts        int64
	iv, token string
}{
	{"", 1700000000, "01010101010101010101010101010101",
		"gAAAAABlU_EAAQEBAQEBAQEBAQEBAQEBAd65-jdry49h2kXYfXzDGvwaErjhG95JQ88f7waNLQRZYSWbcIGJYd-xsnITNr7Rjw=="},
	{"hello", 1700000001, "02020202020202020202020202020202",
		"gAAAAABlU_EBAgICAgICAgICAgICAgICAi_mRSk85Zxo1t1EZzlXWZeQgjhwwT5mqqzUlzjWCrzGmBSmA-wh7SdvExGfHqRDTQ=="},
	{"-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----\n", 1765000000, "03030303030303030303030303030303",
		"gAAAAABpM8NAAwMDAwMDAwMDAwMDAwMDA6CmvPrwHT61s7kqHsspPfZhHB5DX1_E8ReGSjFIQE5N5s5o1g7kYtQOAti3xu9dycRBApgOWkz6kAtViAwk0-vyc9oP-1K0LSCMQJWQfFgg7FcVhwUNusxmz0VgXoODA00xcG_XcnXvK2iVM9l70j8="},
	{"한글 비밀 한글 비밀 한글 비밀 한글 비밀 한글 비밀 ", 1, "04040404040404040404040404040404",
		"gAAAAAAAAAABBAQEBAQEBAQEBAQEBAQEBBbzN2NcS41QPMm9uatR3I68Bhb_4k2B90CEdhHaaBpBY6wA9yni_gycvXGLWHNnvyzDVussj-AjDiBbre7E2nLChraSqlXvhDw752L-rCj_faEBz2mKmke2yArrbQItLO9jbnlBu7OLPsM2OAScCvs="},
}

func TestMatchesPython(t *testing.T) {
	k, err := ParseKey("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		iv, _ := hex.DecodeString(v.iv)
		got, err := k.encryptFromParts([]byte(v.plaintext), v.ts, iv)
		if err != nil || got != v.token {
			t.Errorf("encrypt %q = %q, %v", v.plaintext, got, err)
		}
		pt, err := k.Decrypt(v.token)
		if err != nil || string(pt) != v.plaintext {
			t.Errorf("decrypt %q = %q, %v", v.token, pt, err)
		}
	}
	tok, _ := k.Encrypt([]byte("round trip"))
	if pt, err := k.Decrypt(tok); err != nil || string(pt) != "round trip" {
		t.Errorf("round trip: %q %v", pt, err)
	}
	other, _ := ParseKey("HyAhIiMkJSYnKCkqKywtLi8wMTIzNDU2Nzg5Ojs8PT4=")
	for _, bad := range []string{"", "x", vectors[1].token[:len(vectors[1].token)-4] + "AAA=", "gAAAAA" + vectors[1].token[6:] + "x"} {
		if _, err := k.Decrypt(bad); err != ErrInvalidToken {
			t.Errorf("decrypt %q: %v", bad, err)
		}
	}
	if _, err := other.Decrypt(vectors[1].token); err != ErrInvalidToken {
		t.Errorf("다른 키로 풀렸다: %v", err)
	}
	if _, err := ParseKey("short"); err == nil {
		t.Error("짧은 키를 받았다")
	}
}
