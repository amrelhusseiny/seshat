package memory

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/pkg/errors"
)

// secretKeyBytes is the AES-256 key size.
const secretKeyBytes = 32

// maxProviderSecretBytes bounds a stored credential. Real API keys are far
// shorter; the limit only keeps an accidental paste out of the database.
const maxProviderSecretBytes = 4096

// secretBox encrypts credentials at rest with a key file kept beside the
// database. The key is separate from memory.db on purpose: a database copy,
// dump or export never carries enough to decrypt a stored credential.
type secretBox struct {
	aead cipher.AEAD
}

// secretKeyPath names the key file for a database path. A shared in-memory
// database has nowhere safe to keep a key, so stored credentials are disabled.
func secretKeyPath(dsn string) string {
	if dsn == ":memory:" || strings.HasPrefix(dsn, "file:") {
		return ""
	}
	return dsn + ".key"
}

// loadOrCreateSecretBox opens the key file, creating it owner-only on first
// use. The key is random and never leaves the machine.
func loadOrCreateSecretBox(path string) (*secretBox, error) {
	if path == "" {
		return nil, errors.New("stored credentials need a file-backed memory database")
	}
	key, err := loadOrCreateSecretKey(path)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.Wrap(err, "build credential cipher")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.Wrap(err, "build credential aead")
	}
	return &secretBox{aead: aead}, nil
}

func loadOrCreateSecretKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != secretKeyBytes {
			return nil, errors.Errorf("credential key %s has %d bytes, want %d", path, len(key), secretKeyBytes)
		}
		// Tighten a key file that an earlier install created too permissively.
		_ = os.Chmod(path, 0o600)
		return key, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.Wrap(err, "read credential key")
	}
	key = make([]byte, secretKeyBytes)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, errors.Wrap(err, "generate credential key")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			// Another process won the race; use the key it wrote.
			return loadOrCreateSecretKey(path)
		}
		return nil, errors.Wrap(err, "create credential key")
	}
	if _, err := file.Write(key); err != nil {
		_ = file.Close()
		return nil, errors.Wrap(err, "write credential key")
	}
	if err := file.Close(); err != nil {
		return nil, errors.Wrap(err, "close credential key")
	}
	return key, nil
}

// seal encrypts value for one role. The role is authenticated data, so a
// ciphertext cannot be moved from one provider role to another.
func (b *secretBox) seal(kind ProviderKind, value string) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, errors.Wrap(err, "generate credential nonce")
	}
	return b.aead.Seal(nonce, nonce, []byte(value), []byte(kind)), nil
}

func (b *secretBox) open(kind ProviderKind, payload []byte) (string, error) {
	nonceSize := b.aead.NonceSize()
	if len(payload) <= nonceSize {
		return "", errors.New("the stored credential is corrupt; enter it again")
	}
	plaintext, err := b.aead.Open(nil, payload[:nonceSize], payload[nonceSize:], []byte(kind))
	if err != nil {
		return "", errors.New("the stored credential cannot be decrypted; enter it again in Settings")
	}
	return string(plaintext), nil
}

// providerSecretBox opens the key lazily, so a database that never stores a
// credential works on a read-only volume.
func (d *Database) providerSecretBox() (*secretBox, error) {
	d.secretOnce.Do(func() {
		if d.keyPath == "" {
			d.secretErr = errors.New("stored credentials need a file-backed memory database")
			return
		}
		d.secretBox, d.secretErr = loadOrCreateSecretBox(d.keyPath)
	})
	return d.secretBox, d.secretErr
}
