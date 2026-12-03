package workers

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

func TestSignatureChangesWhenCredentialChanges(t *testing.T) {
	ctx := context.Background()
	db, err := memory.Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("open memory database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.EnsureProviderDefaults(ctx); err != nil {
		t.Fatalf("ensure provider defaults: %v", err)
	}
	config, err := db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil || config == nil {
		t.Fatalf("get provider config: %v", err)
	}
	config.Provider = provider.OpenAICompatibleProviderName
	config.BaseURL = "https://example.invalid/v1"
	config.Model = "embed-small"
	config.Enabled = true
	updated, err := db.UpdateProviderConfig(ctx, *config, memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "1", Interface: "api"})
	if err != nil {
		t.Fatalf("update provider config: %v", err)
	}
	before := signatureOf(updated)

	if err := db.SetProviderSecret(ctx, memory.ProviderKindEmbedding, "sk-replaced-key",
		memory.AuditEntry{ActorKind: memory.ActorUser, ActorID: "1", Interface: "api"}); err != nil {
		t.Fatalf("set provider secret: %v", err)
	}
	after, err := db.GetProviderConfig(ctx, memory.ProviderKindEmbedding)
	if err != nil {
		t.Fatalf("get provider config after credential change: %v", err)
	}
	if after.CredentialVersion == 0 {
		t.Fatal("credential version was not recorded")
	}
	if signatureOf(after) == before {
		t.Fatal("worker signature did not change when the credential changed")
	}
}
