package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/usememos/memos/core/memory/provider"
)

func TestProviderSecretIsEncryptedAndPreferredOverEnvironment(t *testing.T) {
	ctx := context.Background()
	db := newProviderTestDatabase(t)
	t.Setenv("MEMORY_TEST_EMBEDDING_KEY", "key-from-environment")
	config := loadProviderConfig(t, db, ProviderKindEmbedding)
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = "https://example.invalid/v1"
	config.Model = "embed-small"
	config.CredentialEnv = "MEMORY_TEST_EMBEDDING_KEY"
	config.Enabled = true
	entry := AuditEntry{ActorKind: ActorUser, ActorID: "1", Interface: "api"}
	if _, err := db.UpdateProviderConfig(ctx, *config, entry); err != nil {
		t.Fatalf("update provider config: %v", err)
	}
	const storedKey = "sk-stored-credential-123"
	if err := db.SetProviderSecret(ctx, ProviderKindEmbedding, storedKey, entry); err != nil {
		t.Fatalf("set provider secret: %v", err)
	}

	source, err := db.CredentialSource(ctx, ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("credential source: %v", err)
	}
	if source != CredentialSourceStored {
		t.Fatalf("credential source = %q, want %q", source, CredentialSourceStored)
	}
	settings, err := db.ProviderSettings(ctx, ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("provider settings: %v", err)
	}
	if settings.APIKey != storedKey {
		t.Fatalf("api key = %q, want the stored credential", settings.APIKey)
	}

	// The plaintext must not appear in the database file or the audit trail.
	var ciphertext []byte
	if err := db.DB().QueryRowContext(ctx, `SELECT ciphertext FROM provider_secret WHERE kind = ?`, ProviderKindEmbedding).Scan(&ciphertext); err != nil {
		t.Fatalf("read ciphertext: %v", err)
	}
	if len(ciphertext) == 0 || bytes.Contains(ciphertext, []byte(storedKey)) {
		t.Fatal("stored credential is not encrypted")
	}
	events, err := db.ListAudit(ctx, FindAudit{TargetKind: stringPtr("provider")})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatalf("marshal audit: %v", err)
	}
	if bytes.Contains(encoded, []byte(storedKey)) {
		t.Fatal("audit trail contains the credential")
	}

	// The key file is owner-only and separate from the database.
	keyPath := db.keyPath
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode = %o, want 600", info.Mode().Perm())
	}
	databasePath := strings.TrimSuffix(keyPath, ".key")
	if _, err := os.Stat(databasePath); err != nil {
		t.Fatalf("key file %s is not beside the database: %v", keyPath, err)
	}

	if err := db.ClearProviderSecret(ctx, ProviderKindEmbedding, entry); err != nil {
		t.Fatalf("clear provider secret: %v", err)
	}
	source, err = db.CredentialSource(ctx, ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("credential source after clear: %v", err)
	}
	if source != CredentialSourceEnvironment {
		t.Fatalf("credential source after clear = %q, want %q", source, CredentialSourceEnvironment)
	}
	settings, err = db.ProviderSettings(ctx, ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("provider settings after clear: %v", err)
	}
	if settings.APIKey != "key-from-environment" {
		t.Fatalf("api key after clear = %q, want the environment value", settings.APIKey)
	}
}

func TestProviderSecretFailsClosedWhenKeyIsLost(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memory.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open memory database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.EnsureProviderDefaults(ctx); err != nil {
		t.Fatalf("ensure provider defaults: %v", err)
	}
	config := loadProviderConfig(t, db, ProviderKindEmbedding)
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = "https://example.invalid/v1"
	config.Model = "embed-small"
	config.Enabled = true
	if _, err := db.UpdateProviderConfig(ctx, *config, AuditEntry{ActorKind: ActorUser, ActorID: "1"}); err != nil {
		t.Fatalf("update provider config: %v", err)
	}
	if err := db.SetProviderSecret(ctx, ProviderKindEmbedding, "sk-must-not-leak", AuditEntry{ActorKind: ActorUser, ActorID: "1"}); err != nil {
		t.Fatalf("set provider secret: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	if err := os.Remove(path + ".key"); err != nil {
		t.Fatalf("remove key file: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen memory database: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.ProviderSettings(ctx, ProviderKindEmbedding); err == nil {
		t.Fatal("provider settings succeeded without the key file")
	}
}

func TestValidateProviderBaseURL(t *testing.T) {
	valid := []string{
		"https://api.openai.com/v1",
		"http://127.0.0.1:11434/v1",
		"https://gateway.example.com/openai",
	}
	for _, raw := range valid {
		if err := validateProviderBaseURL(raw); err != nil {
			t.Errorf("validateProviderBaseURL(%q) = %v, want nil", raw, err)
		}
	}
	invalid := []string{
		"file:///etc/passwd",
		"ftp://example.com/v1",
		"https://user:pass@example.com/v1",
		"https:///v1",
		"not a url",
		"",
	}
	for _, raw := range invalid {
		if err := validateProviderBaseURL(raw); err == nil {
			t.Errorf("validateProviderBaseURL(%q) = nil, want an error", raw)
		}
	}
}
