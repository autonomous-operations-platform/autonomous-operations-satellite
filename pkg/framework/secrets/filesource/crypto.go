package filesource

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	envelopeVersion = 1
	kdfName         = "pbkdf2-sha256"
	kdfIterations   = 600000
	saltLen         = 16
	keyLen          = 32
)

type envelope struct {
	Version int    `json:"v"`
	KDF     string `json:"kdf"`
	Iter    int    `json:"iter"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

// Encrypt wraps plaintext in an AES-256-GCM envelope whose key is derived from
// passphrase via PBKDF2-SHA256. The JSON output is consumable by LoadEncrypted.
func Encrypt(plaintext, passphrase []byte) ([]byte, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("filesource: generate salt: %w", err)
	}
	gcm, err := deriveGCM(passphrase, salt, kdfIterations)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("filesource: generate nonce: %w", err)
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)
	out, err := json.MarshalIndent(envelope{
		Version: envelopeVersion,
		KDF:     kdfName,
		Iter:    kdfIterations,
		Salt:    base64.StdEncoding.EncodeToString(salt),
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(ciphertext),
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("filesource: marshal envelope: %w", err)
	}
	return out, nil
}

func decrypt(blob, passphrase []byte) ([]byte, error) {
	var env envelope
	if err := json.Unmarshal(blob, &env); err != nil {
		return nil, fmt.Errorf("filesource: parse envelope: %w", err)
	}
	if env.Version != envelopeVersion {
		return nil, fmt.Errorf("filesource: unsupported envelope version %d", env.Version)
	}
	if env.KDF != kdfName {
		return nil, fmt.Errorf("filesource: unsupported kdf %q", env.KDF)
	}
	salt, err := base64.StdEncoding.DecodeString(env.Salt)
	if err != nil {
		return nil, fmt.Errorf("filesource: decode salt: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("filesource: decode nonce: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return nil, fmt.Errorf("filesource: decode data: %w", err)
	}
	iter := env.Iter
	if iter <= 0 {
		iter = kdfIterations
	}
	gcm, err := deriveGCM(passphrase, salt, iter)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("filesource: invalid nonce length")
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("filesource: decrypt failed (wrong passphrase or corrupt file): %w", err)
	}
	return plaintext, nil
}

func deriveGCM(passphrase, salt []byte, iter int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, string(passphrase), salt, iter, keyLen)
	if err != nil {
		return nil, fmt.Errorf("filesource: derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("filesource: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("filesource: new gcm: %w", err)
	}
	return gcm, nil
}
