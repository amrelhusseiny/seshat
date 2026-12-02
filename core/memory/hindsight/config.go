package hindsight

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory/provider"
)

// Environment variable names. The engine is selected by name and stays off
// unless that name is exactly "hindsight"; credentials are read from the
// variable named by HINDSIGHT_CREDENTIAL_ENV and are never stored.
const (
	EngineEnv        = "MEMOS_MEMORY_ENGINE"
	EngineName       = "hindsight"
	BaseURLEnv       = "HINDSIGHT_BASE_URL"
	ModelEnv         = "HINDSIGHT_MODEL"
	CredentialEnvEnv = "HINDSIGHT_CREDENTIAL_ENV"
	TimeoutEnv       = "HINDSIGHT_TIMEOUT_SECONDS"
)

// FromEnvironment builds the adapter when this process selected it. It returns
// (nil, nil) when the engine is not selected, so the caller keeps the built-in
// engine without an error path to ignore.
func FromEnvironment() (*Adapter, error) {
	if strings.TrimSpace(os.Getenv(EngineEnv)) != EngineName {
		return nil, nil
	}
	baseURL := strings.TrimSpace(os.Getenv(BaseURLEnv))
	if baseURL == "" {
		return nil, errors.Errorf("%s is required when %s=%s", BaseURLEnv, EngineEnv, EngineName)
	}
	credentialEnv := strings.TrimSpace(os.Getenv(CredentialEnvEnv))
	if credentialEnv == "" {
		credentialEnv = "HINDSIGHT_API_KEY"
	}
	apiKey := strings.TrimSpace(os.Getenv(credentialEnv))
	if apiKey == "" {
		return nil, errors.Errorf("%s names %s, which is empty", CredentialEnvEnv, credentialEnv)
	}
	model := strings.TrimSpace(os.Getenv(ModelEnv))
	if model == "" {
		model = "hindsight"
	}
	timeout := 30 * time.Second
	if raw := strings.TrimSpace(os.Getenv(TimeoutEnv)); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds <= 0 {
			return nil, errors.Errorf("%s must be a positive number of seconds", TimeoutEnv)
		}
		timeout = time.Duration(seconds) * time.Second
	}
	gateway, err := provider.NewGateway(provider.Settings{
		Kind:           "engine",
		Provider:       provider.HindsightProviderName,
		BaseURL:        baseURL,
		Model:          model,
		APIKey:         apiKey,
		MaxConcurrency: 2,
		BatchSize:      1,
		Timeout:        timeout,
		MaxRetries:     2,
		Generation:     1,
	}, nil, nil)
	if err != nil {
		return nil, errors.Wrap(err, "build hindsight gateway")
	}
	return New(gateway)
}
