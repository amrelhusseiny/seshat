package memory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/provider"
)

// ProviderKind names one independently configurable provider role.
type ProviderKind string

const (
	// ProviderKindEmbedding turns sanitized chunks into vectors.
	ProviderKindEmbedding ProviderKind = "embedding"
	// ProviderKindExtraction turns sanitized chunks into candidate memories.
	ProviderKindExtraction ProviderKind = "extraction"
	// ProviderKindDream turns evidence into dream proposals.
	ProviderKindDream ProviderKind = "dream"
)

// IsValid reports whether the kind is recognized.
func (k ProviderKind) IsValid() bool {
	switch k {
	case ProviderKindEmbedding, ProviderKindExtraction, ProviderKindDream:
		return true
	default:
		return false
	}
}

// ProviderConfig is the persisted, non-secret configuration of one provider
// role. The credential is never stored here: credential_env names the
// environment variable that holds it, and it is resolved at call time.
type ProviderConfig struct {
	Kind              ProviderKind
	Provider          string
	BaseURL           string
	Model             string
	Dimensions        int
	CredentialEnv     string
	MaxConcurrency    int
	RequestsPerMinute int
	BatchSize         int
	TimeoutSeconds    int
	MaxRetries        int
	WorkerCount       int
	Enabled           bool
	Generation        int64
	UpdatedTs         int64
	// CredentialVersion changes whenever the stored credential changes. It is
	// not exposed; it lets a running worker notice a new key without a restart.
	CredentialVersion int64
}

// ProviderStatus is the last known health of a provider role.
type ProviderStatus struct {
	Kind                ProviderKind
	Healthy             bool
	ConsecutiveFailures int
	LastSuccessTs       int64
	LastErrorCode       string
	LastErrorTs         int64
	LastErrorMessage    string
}

const providerConfigSelect = `
SELECT kind, provider, base_url, model, dimensions, credential_env, max_concurrency,
  requests_per_minute, batch_size, timeout_seconds, max_retries, worker_count,
  enabled, generation, updated_ts,
  COALESCE((SELECT updated_ts FROM provider_secret WHERE provider_secret.kind = provider_config.kind), 0)
FROM provider_config`

// EnsureProviderDefaults inserts a disabled row for every provider role. AI is
// off until an administrator configures and enables it.
func (d *Database) EnsureProviderDefaults(ctx context.Context) error {
	now := d.now().Unix()
	defaults := []ProviderConfig{
		{Kind: ProviderKindEmbedding, CredentialEnv: "MEMORY_EMBEDDING_API_KEY", MaxConcurrency: 1, BatchSize: 16, TimeoutSeconds: 60, MaxRetries: 3, WorkerCount: 1, Generation: 1},
		{Kind: ProviderKindExtraction, CredentialEnv: "MEMORY_EXTRACTION_API_KEY", MaxConcurrency: 1, BatchSize: 8, TimeoutSeconds: 90, MaxRetries: 3, WorkerCount: 1, Generation: 1},
		{Kind: ProviderKindDream, CredentialEnv: "MEMORY_DREAM_API_KEY", MaxConcurrency: 1, BatchSize: 4, TimeoutSeconds: 120, MaxRetries: 3, WorkerCount: 1, Generation: 1},
	}
	for _, config := range defaults {
		if _, err := d.db.ExecContext(ctx, `
INSERT INTO provider_config (kind, provider, base_url, model, dimensions, credential_env,
  max_concurrency, requests_per_minute, batch_size, timeout_seconds, max_retries,
  worker_count, enabled, generation, updated_ts)
VALUES (?, '', '', '', 0, ?, ?, 0, ?, ?, ?, ?, 0, 1, ?)
ON CONFLICT (kind) DO NOTHING`,
			config.Kind, config.CredentialEnv, config.MaxConcurrency, config.BatchSize,
			config.TimeoutSeconds, config.MaxRetries, config.WorkerCount, now); err != nil {
			return errors.Wrapf(err, "ensure provider defaults for %s", config.Kind)
		}
		if _, err := d.db.ExecContext(ctx, `
INSERT INTO provider_status (kind, healthy, consecutive_failures) VALUES (?, 1, 0)
ON CONFLICT (kind) DO NOTHING`, config.Kind); err != nil {
			return errors.Wrapf(err, "ensure provider status for %s", config.Kind)
		}
	}
	return nil
}

// ListProviderConfigs returns every provider role in a stable order.
func (d *Database) ListProviderConfigs(ctx context.Context) ([]*ProviderConfig, error) {
	rows, err := d.db.QueryContext(ctx, providerConfigSelect+` ORDER BY kind`)
	if err != nil {
		return nil, errors.Wrap(err, "list provider configs")
	}
	defer rows.Close()
	configs := make([]*ProviderConfig, 0, 3)
	for rows.Next() {
		config, err := scanProviderConfig(rows)
		if err != nil {
			return nil, errors.Wrap(err, "scan provider config")
		}
		configs = append(configs, config)
	}
	return configs, rows.Err()
}

// GetProviderConfig returns one role's configuration, or nil.
func (d *Database) GetProviderConfig(ctx context.Context, kind ProviderKind) (*ProviderConfig, error) {
	row := d.db.QueryRowContext(ctx, providerConfigSelect+` WHERE kind = ?`, kind)
	config, err := scanProviderConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get provider config %s", kind)
	}
	return config, nil
}

func scanProviderConfig(row rowScanner) (*ProviderConfig, error) {
	config := &ProviderConfig{}
	var kind string
	var enabled int
	if err := row.Scan(&kind, &config.Provider, &config.BaseURL, &config.Model, &config.Dimensions,
		&config.CredentialEnv, &config.MaxConcurrency, &config.RequestsPerMinute, &config.BatchSize,
		&config.TimeoutSeconds, &config.MaxRetries, &config.WorkerCount, &enabled,
		&config.Generation, &config.UpdatedTs, &config.CredentialVersion); err != nil {
		return nil, err
	}
	config.Kind = ProviderKind(kind)
	config.Enabled = enabled != 0
	return config, nil
}

// UpdateProviderConfig saves non-secret settings. Changing provider, model or
// dimensions starts a new generation: old vectors are deleted and every source
// with chunks is queued for embedding again, so two vector spaces never mix.
// entry supplies the actor and interface; the action and detail are filled in.
func (d *Database) UpdateProviderConfig(ctx context.Context, config ProviderConfig, entry AuditEntry) (*ProviderConfig, error) {
	if !config.Kind.IsValid() {
		return nil, errors.Errorf("invalid provider kind %q", config.Kind)
	}
	if err := validateProviderConfig(config); err != nil {
		return nil, err
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin provider config update")
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := getProviderConfigTx(ctx, tx, config.Kind)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.Errorf("provider %s is not initialized", config.Kind)
	}
	generation := existing.Generation
	spaceChanged := existing.Provider != config.Provider ||
		existing.Model != config.Model ||
		existing.Dimensions != config.Dimensions
	if spaceChanged {
		generation++
	}
	now := d.now().Unix()
	if _, err := tx.ExecContext(ctx, `
UPDATE provider_config SET provider = ?, base_url = ?, model = ?, dimensions = ?,
  credential_env = ?, max_concurrency = ?, requests_per_minute = ?, batch_size = ?,
  timeout_seconds = ?, max_retries = ?, worker_count = ?, enabled = ?, generation = ?,
  updated_ts = ?
WHERE kind = ?`,
		config.Provider, config.BaseURL, config.Model, config.Dimensions, config.CredentialEnv,
		config.MaxConcurrency, config.RequestsPerMinute, config.BatchSize, config.TimeoutSeconds,
		config.MaxRetries, config.WorkerCount, boolToInt(config.Enabled), generation, now,
		config.Kind); err != nil {
		return nil, errors.Wrapf(err, "update provider config %s", config.Kind)
	}
	if spaceChanged {
		// Vectors from the old space are derived and unrecoverable as-is; they
		// are deleted rather than retained under a generation nothing reads.
		if _, err := tx.ExecContext(ctx, `DELETE FROM embedding`); err != nil {
			return nil, errors.Wrap(err, "clear embeddings for new generation")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM embedding_cache`); err != nil {
			return nil, errors.Wrap(err, "clear embedding cache for new generation")
		}
		if err := enqueueEmbeddingBackfillTx(ctx, tx, d, now); err != nil {
			return nil, err
		}
	} else if config.Enabled && !existing.Enabled {
		// Enabling an already configured provider must process what has
		// accumulated while it was off.
		if err := enqueueEmbeddingBackfillTx(ctx, tx, d, now); err != nil {
			return nil, err
		}
	}
	updated, err := getProviderConfigTx(ctx, tx, config.Kind)
	if err != nil {
		return nil, err
	}
	audit := entry
	audit.Action = "provider.updated"
	audit.TargetKind = "provider"
	audit.TargetID = string(config.Kind)
	if audit.Detail == nil {
		audit.Detail = map[string]any{}
	}
	audit.Detail["provider"] = config.Provider
	audit.Detail["model"] = config.Model
	audit.Detail["dimensions"] = config.Dimensions
	audit.Detail["enabled"] = config.Enabled
	audit.Detail["generation"] = generation
	audit.Detail["vector_space_changed"] = spaceChanged
	if audit.BeforeHash == "" {
		audit.BeforeHash = existing.Provider + "/" + existing.Model
	}
	audit.AfterHash = config.Provider + "/" + config.Model
	if _, err := d.appendAuditTx(ctx, tx, now, audit); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit provider config update")
	}
	return updated, nil
}

// ValidateProviderConfig reports whether a provider configuration is
// internally consistent. Callers that must write another row first, such as
// the credential a configuration depends on, validate here before they touch
// anything, so a rejected form cannot change half its state.
func ValidateProviderConfig(config ProviderConfig) error {
	return validateProviderConfig(config)
}

func validateProviderConfig(config ProviderConfig) error {
	switch config.Provider {
	case "", provider.FakeProviderName, provider.OpenAICompatibleProviderName:
	default:
		return errors.Errorf("unsupported provider %q", config.Provider)
	}
	if config.Enabled {
		if config.Provider == "" || config.Model == "" {
			return errors.New("an enabled provider needs a provider type and a model")
		}
		if config.Provider == provider.OpenAICompatibleProviderName {
			if config.BaseURL == "" {
				return errors.New("an enabled openai compatible provider needs a base url")
			}
			if err := validateProviderBaseURL(config.BaseURL); err != nil {
				return err
			}
		}
	}
	if config.MaxConcurrency < 1 || config.MaxConcurrency > 32 {
		return errors.New("max concurrency must be between 1 and 32")
	}
	if config.RequestsPerMinute < 0 || config.RequestsPerMinute > 6000 {
		return errors.New("requests per minute must be between 0 and 6000")
	}
	if config.BatchSize < 1 || config.BatchSize > 256 {
		return errors.New("batch size must be between 1 and 256")
	}
	if config.TimeoutSeconds < 1 || config.TimeoutSeconds > 600 {
		return errors.New("timeout must be between 1 and 600 seconds")
	}
	if config.MaxRetries < 0 || config.MaxRetries > 10 {
		return errors.New("max retries must be between 0 and 10")
	}
	if config.WorkerCount < 1 || config.WorkerCount > 8 {
		return errors.New("worker count must be between 1 and 8")
	}
	if config.Dimensions < 0 || config.Dimensions > 8192 {
		return errors.New("dimensions must be between 0 and 8192")
	}
	if len(config.CredentialEnv) > 128 {
		return errors.New("credential environment variable name is too long")
	}
	return nil
}

func validateProviderBaseURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("base url is not a valid URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("base url must start with http:// or https://")
	}
	if parsed.Host == "" {
		return errors.New("base url needs a host")
	}
	if parsed.User != nil {
		return errors.New("base url must not embed a username or password; use the API key field")
	}
	if parsed.Fragment != "" {
		return errors.New("base url must not contain a fragment")
	}
	return nil
}

func getProviderConfigTx(ctx context.Context, tx *sql.Tx, kind ProviderKind) (*ProviderConfig, error) {
	row := tx.QueryRowContext(ctx, providerConfigSelect+` WHERE kind = ?`, kind)
	config, err := scanProviderConfig(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get provider config %s", kind)
	}
	return config, nil
}

// enqueueEmbeddingBackfillTx queues every source that has chunks and no vector
// in the current generation. The worker still verifies the version first, so a
// stale job costs nothing.
func enqueueEmbeddingBackfillTx(ctx context.Context, tx *sql.Tx, d *Database, now int64) error {
	rows, err := tx.QueryContext(ctx, `
SELECT DISTINCT s.id, s.observed_version, s.sanitized_hash
FROM source s JOIN chunk c ON c.source_id = s.id
WHERE s.status = 'active' AND s.include_in_memory = 1`)
	if err != nil {
		return errors.Wrap(err, "select sources for embedding backfill")
	}
	type pending struct {
		id      int64
		version string
	}
	targets := make([]pending, 0, 16)
	for rows.Next() {
		var id int64
		var observed, hash string
		if err := rows.Scan(&id, &observed, &hash); err != nil {
			_ = rows.Close()
			return errors.Wrap(err, "scan source for embedding backfill")
		}
		targets = append(targets, pending{id: id, version: versionKeyFor(observed, hash)})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return errors.Wrap(err, "read sources for embedding backfill")
	}
	_ = rows.Close()
	for _, target := range targets {
		sourceID := target.id
		if _, err := d.enqueueJobTx(ctx, tx, now, EnqueueJob{
			Kind:          JobKindEmbed,
			SourceID:      &sourceID,
			SourceVersion: target.version,
		}); err != nil {
			return err
		}
	}
	return nil
}

// ProviderSettings resolves non-secret configuration and the credential into
// provider settings. A credential saved in the interface wins over the
// environment variable named by credential_env.
func (d *Database) ProviderSettings(ctx context.Context, kind ProviderKind) (*provider.Settings, error) {
	config, err := d.GetProviderConfig(ctx, kind)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, nil
	}
	if !config.Enabled {
		return nil, nil
	}
	apiKey, err := d.providerSecret(ctx, kind)
	if err != nil {
		return nil, errors.Wrapf(err, "resolve credential for %s", kind)
	}
	if apiKey == "" && config.CredentialEnv != "" {
		apiKey = os.Getenv(config.CredentialEnv)
	}
	return &provider.Settings{
		Kind:              string(config.Kind),
		Provider:          config.Provider,
		BaseURL:           config.BaseURL,
		Model:             config.Model,
		Dimensions:        config.Dimensions,
		APIKey:            strings.TrimSpace(apiKey),
		MaxConcurrency:    config.MaxConcurrency,
		RequestsPerMinute: config.RequestsPerMinute,
		BatchSize:         config.BatchSize,
		Timeout:           time.Duration(config.TimeoutSeconds) * time.Second,
		MaxRetries:        config.MaxRetries,
		Generation:        config.Generation,
	}, nil
}

// BuildGateway builds the gateway for an enabled provider, or returns nil when
// the provider is disabled or not configured. The gateway is cached per role
// and configuration, so every caller shares one concurrency budget.
func (d *Database) BuildGateway(ctx context.Context, kind ProviderKind) (*provider.Gateway, error) {
	settings, err := d.ProviderSettings(ctx, kind)
	if err != nil || settings == nil {
		return nil, err
	}
	signature := gatewaySignature(*settings)
	d.gatewayMu.Lock()
	defer d.gatewayMu.Unlock()
	if cached, ok := d.gateways[kind]; ok && cached.signature == signature {
		return cached.gateway, nil
	}
	gateway, err := provider.NewGateway(*settings, d, d)
	if err != nil {
		return nil, err
	}
	if d.gateways == nil {
		d.gateways = map[ProviderKind]cachedGateway{}
	}
	d.gateways[kind] = cachedGateway{signature: signature, gateway: gateway}
	return gateway, nil
}

// gatewaySignature identifies the settings a gateway was built from. It is a
// hash so a credential is never kept in a comparable string.
func gatewaySignature(settings provider.Settings) string {
	hash := sha256.New()
	for _, field := range []string{
		settings.Kind, settings.Provider, settings.BaseURL, settings.Model, settings.APIKey,
		strconv.Itoa(settings.Dimensions), strconv.Itoa(settings.MaxConcurrency),
		strconv.Itoa(settings.RequestsPerMinute), strconv.Itoa(settings.BatchSize),
		settings.Timeout.String(), strconv.Itoa(settings.MaxRetries),
		strconv.FormatInt(settings.Generation, 10),
	} {
		_, _ = hash.Write([]byte(field))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// ListProviderStatuses returns the last known health of every provider role.
func (d *Database) ListProviderStatuses(ctx context.Context) ([]*ProviderStatus, error) {
	rows, err := d.db.QueryContext(ctx, `
SELECT kind, healthy, consecutive_failures, last_success_ts, last_error_code,
  last_error_ts, last_error_message
FROM provider_status ORDER BY kind`)
	if err != nil {
		return nil, errors.Wrap(err, "list provider statuses")
	}
	defer rows.Close()
	statuses := make([]*ProviderStatus, 0, 3)
	for rows.Next() {
		status := &ProviderStatus{}
		var kind string
		var healthy int
		if err := rows.Scan(&kind, &healthy, &status.ConsecutiveFailures, &status.LastSuccessTs,
			&status.LastErrorCode, &status.LastErrorTs, &status.LastErrorMessage); err != nil {
			return nil, errors.Wrap(err, "scan provider status")
		}
		status.Kind = ProviderKind(kind)
		status.Healthy = healthy != 0
		statuses = append(statuses, status)
	}
	return statuses, rows.Err()
}

// RecordUsage implements provider.UsageSink.
func (d *Database) RecordUsage(ctx context.Context, usage provider.Usage) error {
	if _, err := d.db.ExecContext(ctx, `
INSERT INTO provider_usage (ts, kind, provider, model, operation, outcome, input_units,
  output_units, requests)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.now().Unix(), usage.Kind, usage.Provider, usage.Model, usage.Operation, usage.Outcome,
		usage.InputUnits, usage.OutputUnits, usage.Requests); err != nil {
		return errors.Wrap(err, "record provider usage")
	}
	return nil
}

// RecordProviderSuccess implements provider.HealthSink.
func (d *Database) RecordProviderSuccess(ctx context.Context, kind string) error {
	if _, err := d.db.ExecContext(ctx, `
UPDATE provider_status SET healthy = 1, consecutive_failures = 0, last_success_ts = ?
WHERE kind = ?`, d.now().Unix(), kind); err != nil {
		return errors.Wrapf(err, "record provider success for %s", kind)
	}
	return nil
}

// RecordProviderFailure implements provider.HealthSink. It stores three
// consecutive failures before the provider is reported unhealthy, so one
// transient blip does not alarm the user.
func (d *Database) RecordProviderFailure(ctx context.Context, kind string, code provider.ErrorCode, message string) error {
	now := d.now().Unix()
	if _, err := d.db.ExecContext(ctx, `
UPDATE provider_status SET
  consecutive_failures = consecutive_failures + 1,
  healthy = CASE WHEN consecutive_failures + 1 >= 3 THEN 0 ELSE healthy END,
  last_error_code = ?, last_error_ts = ?, last_error_message = ?
WHERE kind = ?`, string(code), now, message, kind); err != nil {
		return errors.Wrapf(err, "record provider failure for %s", kind)
	}
	return nil
}

// UsageSummary totals provider usage since a timestamp.
type UsageSummary struct {
	Requests    int64
	Failures    int64
	InputUnits  int64
	OutputUnits int64
	SinceTs     int64
}

// GetUsageSummary totals usage since the given time.
func (d *Database) GetUsageSummary(ctx context.Context, since time.Time) (*UsageSummary, error) {
	summary := &UsageSummary{SinceTs: since.Unix()}
	err := d.db.QueryRowContext(ctx, `
SELECT COUNT(*),
  COALESCE(SUM(CASE WHEN outcome <> 'ok' THEN 1 ELSE 0 END), 0),
  COALESCE(SUM(input_units), 0),
  COALESCE(SUM(output_units), 0)
FROM provider_usage WHERE ts >= ?`, since.Unix()).Scan(
		&summary.Requests, &summary.Failures, &summary.InputUnits, &summary.OutputUnits)
	if err != nil {
		return nil, errors.Wrap(err, "read provider usage summary")
	}
	return summary, nil
}
