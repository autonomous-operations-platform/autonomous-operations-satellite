package filesource_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/autonomous-operations-platform/autonomous-operations-satellite/pkg/framework/secrets/filesource"
)

func plaintextFile(t *testing.T, entries map[string]string) string {
	t.Helper()
	raw := make(map[string]string, len(entries))
	for k, v := range entries {
		raw[k] = base64.StdEncoding.EncodeToString([]byte(v))
	}
	data, _ := json.Marshal(raw)
	p := filepath.Join(t.TempDir(), "secrets.json")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return p
}

func encryptedFile(t *testing.T, entries map[string]string, passphrase string) string {
	t.Helper()
	raw := make(map[string]string, len(entries))
	for k, v := range entries {
		raw[k] = base64.StdEncoding.EncodeToString([]byte(v))
	}
	plain, _ := json.Marshal(raw)
	blob, err := filesource.Encrypt(plain, []byte(passphrase))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	p := filepath.Join(t.TempDir(), "secrets.enc.json")
	if err := os.WriteFile(p, blob, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return p
}

func TestLoad_FetchOK(t *testing.T) {
	s, err := filesource.Load(plaintextFile(t, map[string]string{"aos/doris#password": "s3cr3t"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	v, err := s.Fetch(context.Background(), "aos/doris#password")
	if err != nil || v != "s3cr3t" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestFetch_NotFound(t *testing.T) {
	s, _ := filesource.Load(plaintextFile(t, map[string]string{"other#k": "v"}))
	if _, err := s.Fetch(context.Background(), "missing#k"); !errors.Is(err, filesource.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	if _, err := filesource.Load("/nonexistent/secrets.json"); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoad_InvalidBase64(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secrets.json")
	data, _ := json.Marshal(map[string]string{"id#f": "not!base64@@"})
	_ = os.WriteFile(p, data, 0o600)
	if _, err := filesource.Load(p); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoad_InvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "secrets.json")
	_ = os.WriteFile(p, []byte("{invalid"), 0o600)
	if _, err := filesource.Load(p); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadEncrypted_RoundTrip(t *testing.T) {
	p := encryptedFile(t, map[string]string{"aos/doris#password": "s3cr3t"}, "correct horse")
	s, err := filesource.LoadEncrypted(p, []byte("correct horse"))
	if err != nil {
		t.Fatalf("LoadEncrypted: %v", err)
	}
	v, err := s.Fetch(context.Background(), "aos/doris#password")
	if err != nil || v != "s3cr3t" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestLoadEncrypted_WrongPassphrase(t *testing.T) {
	p := encryptedFile(t, map[string]string{"id#f": "v"}, "right")
	if _, err := filesource.LoadEncrypted(p, []byte("wrong")); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadEncrypted_Tampered(t *testing.T) {
	p := encryptedFile(t, map[string]string{"id#f": "v"}, "pw")
	blob, _ := os.ReadFile(p)
	blob[len(blob)-10] ^= 0xff
	_ = os.WriteFile(p, blob, 0o600)
	if _, err := filesource.LoadEncrypted(p, []byte("pw")); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadEncrypted_MissingFile(t *testing.T) {
	if _, err := filesource.LoadEncrypted("/nonexistent/e.json", []byte("pw")); err == nil {
		t.Fatal("expected error")
	}
}

func writeRaw(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "e.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return p
}

func TestLoadEncrypted_MalformedEnvelope(t *testing.T) {
	cases := map[string]string{
		"not json":      "{",
		"bad version":   `{"v":2,"kdf":"pbkdf2-sha256","iter":1,"salt":"AA==","nonce":"AA==","data":"AA=="}`,
		"bad kdf":       `{"v":1,"kdf":"scrypt","iter":1,"salt":"AA==","nonce":"AA==","data":"AA=="}`,
		"bad salt b64":  `{"v":1,"kdf":"pbkdf2-sha256","iter":1,"salt":"!!","nonce":"AA==","data":"AA=="}`,
		"bad nonce b64": `{"v":1,"kdf":"pbkdf2-sha256","iter":1,"salt":"AA==","nonce":"!!","data":"AA=="}`,
		"bad data b64":  `{"v":1,"kdf":"pbkdf2-sha256","iter":1,"salt":"AA==","nonce":"AA==","data":"!!"}`,
		"short nonce":   `{"v":1,"kdf":"pbkdf2-sha256","iter":1,"salt":"AAAA","nonce":"AA==","data":"AAAA"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := filesource.LoadEncrypted(writeRaw(t, content), []byte("pw")); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoadEncrypted_DefaultIterWhenZero(t *testing.T) {
	raw := map[string]string{"id#f": base64.StdEncoding.EncodeToString([]byte("v"))}
	plain, _ := json.Marshal(raw)
	blob, err := filesource.Encrypt(plain, []byte("pw"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	var env map[string]any
	_ = json.Unmarshal(blob, &env)
	env["iter"] = 0
	edited, _ := json.Marshal(env)
	s, err := filesource.LoadEncrypted(writeRaw(t, string(edited)), []byte("pw"))
	if err != nil {
		t.Fatalf("LoadEncrypted: %v", err)
	}
	if v, err := s.Fetch(context.Background(), "id#f"); err != nil || v != "v" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestLoadEncrypted_DecryptsToInvalidJSON(t *testing.T) {
	blob, err := filesource.Encrypt([]byte("{not json"), []byte("pw"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := filesource.LoadEncrypted(writeRaw(t, string(blob)), []byte("pw")); err == nil {
		t.Fatal("expected error")
	}
}

func TestEncrypt_DistinctCiphertext(t *testing.T) {
	a, _ := filesource.Encrypt([]byte("{}"), []byte("pw"))
	b, _ := filesource.Encrypt([]byte("{}"), []byte("pw"))
	if string(a) == string(b) {
		t.Fatal("ciphertext should differ")
	}
}
