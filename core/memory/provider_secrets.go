package memory

import (
	"context"
	"database/sql"
	"os"
	"strings"

	"github.com/pkg/errors"
)

// Credential sources reported by CredentialSource. A stored credential wins
// over an environment variable, because it was set explicitly in the interface.
const (
	CredentialSourceNone        = "none"
	CredentialSourceStored      = "stored"
	CredentialSourceEnvironment = "environment"
)

// SetProviderSecret stores one role's credential. The value is encrypted with
// the key file beside memory.db, never logged, never written to the audit
// trail, and never returned by an API.
func (d *Database) SetProviderSecret(ctx context.Context, kind ProviderKind, value string, entry AuditEntry) error {
	if !kind.IsValid() {
		return errors.Errorf("invalid provider kind %q", kind)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("the credential is empty")
	}
	if len(value) > maxProviderSecretBytes {
		return errors.Errorf("the credential is longer than %d bytes", maxProviderSecretBytes)
	}
	box, err := d.providerSecretBox()
	if err != nil {
		return err
	}
	payload, err := box.seal(kind, value)
	if err != nil {
		return err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin credential save")
	}
	defer func() { _ = tx.Rollback() }()
	now := d.now().Unix()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO provider_secret (kind, ciphertext, updated_ts) VALUES (?, ?, ?)
ON CONFLICT (kind) DO UPDATE SET ciphertext = excluded.ciphertext, updated_ts = excluded.updated_ts`,
		kind, payload, d.now().UnixNano()); err != nil {
		return errors.Wrapf(err, "store credential for %s", kind)
	}
	audit := entry
	audit.Action = "provider.credential_updated"
	audit.TargetKind = "provider"
	audit.TargetID = string(kind)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["source"] = CredentialSourceStored
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit credential save")
	}
	return nil
}

// ClearProviderSecret removes a stored credential. The role can still resolve
// a credential from the environment variable named in credential_env.
func (d *Database) ClearProviderSecret(ctx context.Context, kind ProviderKind, entry AuditEntry) error {
	if !kind.IsValid() {
		return errors.Errorf("invalid provider kind %q", kind)
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "begin credential removal")
	}
	defer func() { _ = tx.Rollback() }()
	now := d.now().Unix()
	result, err := tx.ExecContext(ctx, `DELETE FROM provider_secret WHERE kind = ?`, kind)
	if err != nil {
		return errors.Wrapf(err, "remove credential for %s", kind)
	}
	removed, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "count removed credentials")
	}
	if removed > 0 {
		audit := entry
		audit.Action = "provider.credential_cleared"
		audit.TargetKind = "provider"
		audit.TargetID = string(kind)
		if audit.Detail == nil {
			audit.Detail = map[string]any{}
		}
		audit.Detail["source"] = CredentialSourceNone
		if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "commit credential removal")
	}
	return nil
}

// hasStoredProviderSecret reports whether a role has an encrypted credential,
// without decrypting it. A missing key file still counts as stored: the
// interface should tell the operator that a credential exists but cannot be
// read, rather than silently behaving as if none was configured.
func (d *Database) hasStoredProviderSecret(ctx context.Context, kind ProviderKind) (bool, error) {
	var one int
	err := d.db.QueryRowContext(ctx, `SELECT 1 FROM provider_secret WHERE kind = ?`, kind).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.Wrapf(err, "read stored credential for %s", kind)
	}
	return true, nil
}

// providerSecret decrypts one role's credential, or returns "" when none is
// stored. A damaged key file is an error, not a silent fallback: calling a
// provider without the credential the operator configured is worse than
// surfacing the problem.
func (d *Database) providerSecret(ctx context.Context, kind ProviderKind) (string, error) {
	var payload []byte
	err := d.db.QueryRowContext(ctx, `SELECT ciphertext FROM provider_secret WHERE kind = ?`, kind).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errors.Wrapf(err, "read stored credential for %s", kind)
	}
	box, err := d.providerSecretBox()
	if err != nil {
		return "", err
	}
	return box.open(kind, payload)
}

// CredentialSource reports where the effective credential for a role comes
// from: a stored secret, the environment variable named in its configuration,
// or nowhere. It never returns the credential itself.
func (d *Database) CredentialSource(ctx context.Context, kind ProviderKind) (string, error) {
	config, err := d.GetProviderConfig(ctx, kind)
	if err != nil {
		return "", err
	}
	if config == nil {
		return CredentialSourceNone, nil
	}
	stored, err := d.hasStoredProviderSecret(ctx, kind)
	if err != nil {
		return "", err
	}
	if stored {
		return CredentialSourceStored, nil
	}
	if config.CredentialEnv != "" && strings.TrimSpace(os.Getenv(config.CredentialEnv)) != "" {
		return CredentialSourceEnvironment, nil
	}
	return CredentialSourceNone, nil
}
