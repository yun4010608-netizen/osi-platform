package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/hkdf"
)

// awsTagsClaim 은 AWS 세션 태그 클레임이다 (docs/state-lock-access.md). Hub 역할을 맡을 때 세션에 붙고 transitive 다.
const awsTagsClaim = "https://aws.amazon.com/tags"

// tagValue 는 AWS 태그 값 규칙이다: 문자·숫자·공백과 _ . : / = + - @, 256자까지.
// Python 정규식(str)의 \w 는 유니코드 문자·숫자·_, \s 는 유니코드 공백과 \v·\x1c-\x1f·\x85 다.
var tagValue = regexp.MustCompile(`^[\p{L}\p{N}_\p{Z}\t\n\v\f\r\x{1c}-\x{1f}\x{85}.:/=+\-@]{0,256}$`)

var hkdfInfo = []byte("osi/oidc-private-key/v2")

// keyManager 는 Python oidc/key_manager.py 다. RSA 2048 서명 키를 oidc_keys 에 AES-256-GCM 으로 암호화해 둔다
// (IV·암호문·태그를 따로 저장). 키를 만드는 방식 2 는 HKDF-SHA256(비밀값 전체), 1 은 비밀값 앞 32바이트다.
// 읽기는 두 방식 모두 된다.
type keyManager struct {
	db           *sql.DB
	store        store
	legacyKey    []byte
	hkdfKey      []byte
	version      int
	tokenMinutes int
	log          *slog.Logger
	now          func() time.Time
}

func newKeyManager(st store, secret string, version, tokenMinutes int, log *slog.Logger) keyManager {
	legacy := []byte(secret)
	if len(legacy) >= 32 {
		legacy = legacy[:32]
	} else {
		legacy = append(legacy, make([]byte, 32-len(legacy))...)
	}
	derived := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, []byte(secret), nil, hkdfInfo), derived); err != nil {
		panic(err)
	}
	return keyManager{db: st.db, store: st, legacyKey: legacy, hkdfKey: derived, version: version, tokenMinutes: tokenMinutes,
		log: log, now: st.now}
}

func (k keyManager) writeKey() []byte {
	if k.version == 2 {
		return k.hkdfKey
	}
	return k.legacyKey
}

func encryptWith(key, plain []byte) (iv, ct, tag []byte) {
	block, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	gcm, _ := cipher.NewGCM(block)
	iv = make([]byte, gcm.NonceSize())
	rand.Read(iv)
	sealed := gcm.Seal(nil, iv, plain, nil)
	return iv, sealed[:len(sealed)-16], sealed[len(sealed)-16:]
}

// decrypt 는 방식 2, 1 순서로 푼다. AES-GCM 은 키가 틀리면 태그에서 실패하므로 섞이지 않는다.
func (k keyManager) decrypt(iv, ct, tag []byte) ([]byte, int, error) {
	for _, v := range []struct {
		version int
		key     []byte
	}{{2, k.hkdfKey}, {1, k.legacyKey}} {
		block, _ := aes.NewCipher(v.key)
		gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
		if err != nil {
			return nil, 0, err
		}
		if plain, err := gcm.Open(nil, iv, append(append([]byte{}, ct...), tag...), nil); err == nil {
			return plain, v.version, nil
		}
	}
	return nil, 0, errors.New("OIDC 개인 키를 풀지 못했다 (암호화 비밀값이 바뀌었나?)")
}

type oidcKey struct {
	keyID, publicPEM string
	ct, iv, tag      []byte
}

func (k keyManager) keys(ctx context.Context, where string, args ...any) ([]oidcKey, error) {
	rows, err := k.db.QueryContext(ctx, "SELECT key_id, public_key_pem, encrypted_private_key, encryption_iv, encryption_tag FROM oidc_keys WHERE "+
		where+" ORDER BY key_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []oidcKey
	for rows.Next() {
		var o oidcKey
		if err := rows.Scan(&o.keyID, &o.publicPEM, &o.ct, &o.iv, &o.tag); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (k keyManager) generateKeyID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return "key_" + k.now().UTC().Format("20060102") + "_" + hex.EncodeToString(b)
}

// insertKey 는 새 키 쌍을 만들어 현재 키로 넣는다.
func (k keyManager) insertKey(ctx context.Context, tx *sql.Tx) (string, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", err
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return "", err
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	iv, ct, tag := encryptWith(k.writeKey(), privPEM)
	keyID := k.generateKeyID()
	_, err = tx.ExecContext(ctx, `INSERT INTO oidc_keys (key_id, public_key_pem, encrypted_private_key, encryption_iv, encryption_tag,
		algorithm, key_size, is_active, is_current, is_previous, created_at) VALUES (?, ?, ?, ?, ?, 'RS256', '2048', 1, 1, 0, ?)`,
		keyID, pubPEM, ct, iv, tag, k.now().UTC())
	return keyID, err
}

// ensureInitialKey 는 현재 키가 없으면 만들고, 방식 1 로 암호화된 키를 방식 2 로 옮긴다 (시작 잠금 안에서 부른다).
func (k keyManager) ensureInitialKey(ctx context.Context) error {
	current, err := k.keys(ctx, "is_current = 1")
	if err != nil {
		return err
	}
	if len(current) == 0 {
		tx, err := k.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := k.insertKey(ctx, tx); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		k.log.Info("Initial OIDC key pair generated and persisted")
	}
	_, err = k.reencryptLegacy(ctx)
	return err
}

// reencryptLegacy 는 방식 1 로 암호화된 키를 방식 2 로 다시 암호화한다 (읽은 IV 가 그대로일 때만: 여러 인스턴스가 돌려도 한 번).
func (k keyManager) reencryptLegacy(ctx context.Context) (int, error) {
	if k.version != 2 {
		return 0, nil
	}
	all, err := k.keys(ctx, "1 = 1")
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, o := range all {
		plain, version, err := k.decrypt(o.iv, o.ct, o.tag)
		if err != nil {
			k.log.Error("OIDC 키를 풀지 못해 다시 암호화하지 않았다: " + o.keyID)
			continue
		}
		if version == 2 {
			continue
		}
		iv, ct, tag := encryptWith(k.hkdfKey, plain)
		n, err := k.store.exec(ctx, `UPDATE oidc_keys SET encrypted_private_key = ?, encryption_iv = ?, encryption_tag = ?
			WHERE key_id = ? AND encryption_iv = ?`, ct, iv, tag, o.keyID, o.iv)
		if err != nil {
			return changed, err
		}
		changed += int(n)
	}
	if changed > 0 {
		k.log.Info(fmt.Sprintf("OIDC 키 %d개를 HKDF 방식으로 다시 암호화했다", changed))
	}
	return changed, nil
}

// cleanupExpiredPrevious 는 유예가 끝난 이전 키를 JWKS 에서 뺀다.
func (k keyManager) cleanupExpiredPrevious(ctx context.Context) error {
	_, err := k.store.exec(ctx, "UPDATE oidc_keys SET is_previous = 0, is_active = 0 WHERE is_previous = 1 AND previous_expires_at <= ?",
		k.now().UTC())
	return err
}

type rotation struct {
	newKeyID, previousKeyID string
	previousExpiresAt       *time.Time
	rotatedAt               time.Time
}

// rotate 는 서명 키를 바꾼다. 잠금(GET_LOCK)과 트랜잭션 안에서 해서 동시에 돌아도 현재 키는 하나다
// (Python 은 잠금 없이 해서 현재 키가 둘이 될 수 있었다).
func (k keyManager) rotate(ctx context.Context) (rotation, error) {
	var r rotation
	err := k.store.lock(ctx, "osi_oidc_key_rotation", 30*time.Second, func() error {
		if err := k.cleanupExpiredPrevious(ctx); err != nil {
			return err
		}
		tx, err := k.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var old sql.NullString
		if err := tx.QueryRowContext(ctx, "SELECT key_id FROM oidc_keys WHERE is_current = 1 ORDER BY key_id LIMIT 1 FOR UPDATE").Scan(&old); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := k.now().UTC()
		expires := now.Add(time.Duration(k.tokenMinutes) * time.Minute)
		if old.Valid {
			if _, err := tx.ExecContext(ctx, "UPDATE oidc_keys SET is_previous = 0, is_active = 0 WHERE is_previous = 1"); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE oidc_keys SET is_current = 0, is_active = 0, is_previous = 1, previous_expires_at = ?,
				rotated_at = ? WHERE is_current = 1`, expires, now); err != nil {
				return err
			}
			r.previousKeyID, r.previousExpiresAt = old.String, &expires
		}
		if r.newKeyID, err = k.insertKey(ctx, tx); err != nil {
			return err
		}
		r.rotatedAt = k.now().UTC()
		return tx.Commit()
	})
	return r, err
}

func (k keyManager) currentKeyID(ctx context.Context) (string, error) {
	keys, err := k.keys(ctx, "is_current = 1")
	if err != nil || len(keys) == 0 {
		return "", err
	}
	return keys[0].keyID, nil
}

// previous 는 유예 중인 이전 키 id 와 끝나는 시각이다 (없으면 "").
func (k keyManager) previous(ctx context.Context) (string, *time.Time, error) {
	if err := k.cleanupExpiredPrevious(ctx); err != nil {
		return "", nil, err
	}
	var id string
	var expires sql.NullTime
	err := k.db.QueryRowContext(ctx, "SELECT key_id, previous_expires_at FROM oidc_keys WHERE is_previous = 1 ORDER BY key_id LIMIT 1").
		Scan(&id, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil || !expires.Valid {
		return id, nil, err
	}
	return id, &expires.Time, nil
}

// jwks 는 현재·이전 키의 공개 키다.
func (k keyManager) jwks(ctx context.Context) ([]map[string]string, error) {
	if err := k.cleanupExpiredPrevious(ctx); err != nil {
		return nil, err
	}
	keys, err := k.keys(ctx, "is_current = 1 OR is_previous = 1")
	if err != nil {
		return nil, err
	}
	out := []map[string]string{}
	for _, o := range keys {
		block, _ := pem.Decode([]byte(o.publicPEM))
		if block == nil {
			return nil, errors.New("공개 키 PEM 을 읽지 못했다: " + o.keyID)
		}
		pub, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("RSA 공개 키가 아니다: " + o.keyID)
		}
		out = append(out, map[string]string{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": o.keyID,
			"n": base64.RawURLEncoding.EncodeToString(rsaPub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaPub.E)).Bytes())})
	}
	return out, nil
}

type sessionTagError struct{ key, value string }

func (e sessionTagError) Error() string {
	return fmt.Sprintf("세션 태그 %s 에 AWS 태그로 쓸 수 없는 문자가 있습니다: %s", e.key, pyRepr(e.value))
}

// runTokenRequest 는 Python generate_run_token 의 인자다.
type runTokenRequest struct {
	organizationID, projectID, workspaceID, runID, audience, issuer string
	tags                                                            map[string]string
}

// runToken 은 AWS STS AssumeRoleWithWebIdentity 에 쓰는 RS256 토큰이다 (Python oidc/token_generator.py).
func (k keyManager) runToken(ctx context.Context, req runTokenRequest, defaultIssuer string, minutes int) (string, error) {
	keyID, err := k.currentKeyID(ctx)
	if err != nil {
		return "", err
	}
	if keyID == "" {
		return "", errors.New("No active signing key available")
	}
	found, err := k.keys(ctx, "key_id = ?", keyID)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", fmt.Errorf("Private key not found for key_id=%s", keyID)
	}
	plain, _, err := k.decrypt(found[0].iv, found[0].ct, found[0].tag)
	if err != nil {
		return "", err
	}
	priv, err := jwt.ParseRSAPrivateKeyFromPEM(plain)
	if err != nil {
		return "", err
	}
	issuer := req.issuer
	if issuer == "" {
		issuer = defaultIssuer
	}
	now := k.now().Unix()
	c := claims{{"iss", strings.TrimRight(issuer, "/")},
		{"sub", "organization:" + req.organizationID + ":project:" + req.projectID + ":workspace:" + req.workspaceID},
		{"aud", req.audience}, {"iat", now}, {"exp", now + int64(minutes)*60},
		{"organization_id", req.organizationID}, {"project_id", req.projectID}, {"workspace_id", req.workspaceID}, {"run_id", req.runID}}
	if len(req.tags) > 0 {
		keysSorted := make([]string, 0, len(req.tags))
		for key := range req.tags {
			keysSorted = append(keysSorted, key)
		}
		sort.Strings(keysSorted)
		for _, key := range keysSorted {
			if !tagValue.MatchString(req.tags[key]) {
				return "", sessionTagError{key, req.tags[key]}
			}
		}
		c = append(c, claimField{awsTagsClaim, claims{{"principal_tags", principalOrdered(req.tags)}, {"transitive_tag_keys", keysSorted}}})
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	token.Header["kid"] = keyID
	signed, err := token.SignedString(priv)
	if err != nil {
		return "", err
	}
	k.log.Info(fmt.Sprintf("Run_Token generated for run=%s workspace=%s (kid=%s, exp=%d)", req.runID, req.workspaceID, keyID, now+int64(minutes)*60))
	return signed, nil
}

// pyRepr 는 Python repr(str) 이다 (작은따옴표, 안에 작은따옴표만 있으면 큰따옴표).
func pyRepr(s string) string {
	quote := "'"
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = `"`
	}
	var b strings.Builder
	b.WriteString(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case string(r) == quote:
			b.WriteString(`\` + quote)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteString(quote)
	return b.String()
}

// principalOrdered 는 Python dict 순서(osi-kind 다음 osi-state-key)대로 principal_tags 를 만든다.
func principalOrdered(tags map[string]string) claims {
	var out claims
	for _, key := range []string{"osi-kind", "osi-state-key"} {
		if v, ok := tags[key]; ok {
			out = append(out, claimField{key, []string{v}})
		}
	}
	return out
}
