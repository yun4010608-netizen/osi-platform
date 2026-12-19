package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"osi/internal/pyjson"
)

// sealer 는 Python EncryptionService 다: AES-256-GCM, 키는 64자 hex, 암호문은 base64(nonce 12 ‖ ct ‖ tag 16), AAD 없음.
type sealer struct{ aead cipher.AEAD }

func newSealer(hexKey string) (sealer, error) {
	if hexKey == "" {
		return sealer{}, errors.New("암호화 키가 설정되지 않았습니다.")
	}
	key, err := hex.DecodeString(hexKey)
	if err != nil || len(key) != 32 {
		return sealer{}, errors.New("AES-256 키는 32바이트(64자 hex)여야 합니다.")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return sealer{}, err
	}
	aead, err := cipher.NewGCM(block)
	return sealer{aead}, err
}

func (s sealer) encrypt(plain string) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s sealer) decrypt(text string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return "", err
	}
	n := s.aead.NonceSize()
	if len(raw) < n {
		return "", errors.New("암호문이 너무 짧다")
	}
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(plain) {
		return "", errors.New("복호화한 값이 UTF-8 이 아니다")
	}
	return string(plain), nil
}

// data 는 백엔드에 두는 시크릿 한 건이다 (Python 의 dict, 키 순서도 같다).
type data struct {
	Value, Name, Scope, ScopeID, SecretID string
	Sensitive                             bool
}

// plainJSON 은 Vault·AWS 에 두는 꼴: {"value", "name", "scope", "scope_id", "sensitive", "secret_id"}.
func (d data) plainJSON() string {
	return pyjson.Dumps(pyjson.KV("value", d.Value, "name", d.Name, "scope", d.Scope, "scope_id", d.ScopeID,
		"sensitive", d.Sensitive, "secret_id", d.SecretID))
}

// sealedJSON 은 local 백엔드가 secret_values.data 에 두는 꼴: value 를 빼고 encrypted_value 를 맨 뒤에.
func (d data) sealedJSON(encrypted string) string {
	return pyjson.Dumps(pyjson.KV("name", d.Name, "scope", d.Scope, "scope_id", d.ScopeID,
		"sensitive", d.Sensitive, "secret_id", d.SecretID, "encrypted_value", encrypted))
}

func parseStored(raw []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, errors.New("시크릿 데이터가 JSON 객체가 아니다")
	}
	return m, nil
}

func stringField(m map[string]json.RawMessage, k string) (*string, error) {
	raw, ok := m[k]
	if !ok {
		return nil, nil
	}
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("%s 가 문자열이 아니다", k)
	}
	return s, nil
}
