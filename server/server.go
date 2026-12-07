package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"
	"uuid"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memopayload"
	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/dreaming"
	"github.com/usememos/memos/core/memory/embedding"
	"github.com/usememos/memos/core/memory/engine"
	"github.com/usememos/memos/core/memory/extraction"
	"github.com/usememos/memos/core/memory/hindsight"
	"github.com/usememos/memos/core/memory/provider"
	"github.com/usememos/memos/core/memory/reconcile"
	"github.com/usememos/memos/core/memory/workers"
	"github.com/usememos/memos/internal/clientip"
	"github.com/usememos/memos/internal/httphandler"
	"github.com/usememos/memos/internal/profile"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/api"
	"github.com/usememos/memos/server/fileserver"
	"github.com/usememos/memos/server/frontend"
	"github.com/usememos/memos/server/mcp"
	"github.com/usememos/memos/store"
)

const (
	shutdownTimeout = 10 * time.Second

	// readHeaderTimeout bounds how long a client may take to send request
	// headers, so idle or slow connections cannot pin a worker forever. Bodies
	// and responses are not bounded here: uploads and SSE streams are
	// legitimately long, and the request context still ends on disconnect.
	readHeaderTimeout = 15 * time.Second
	// idleTimeout closes keep-alive connections that send nothing.
	idleTimeout = 2 * time.Minute
)

// healthzDatabaseTimeout bounds the database ping behind /healthz.
const healthzDatabaseTimeout = 2 * time.Second

type Server struct {
	Secret  string
	Profile *profile.Profile
	Store   *store.Store

	// Memory is the long-term memory database, separate from the Memos
	// database. Memory is nil only if opening it failed before the server
	// started.
	Memory *memory.Database

	handler    http.Handler
	httpServer *http.Server
	apiService *api.APIService

	// backgroundCancel stops the startup jobs, and backgroundJobs waits for
	// them, before the store closes.
	backgroundCancel context.CancelFunc
	backgroundJobs   sync.WaitGroup
}

func NewServer(ctx context.Context, profile *profile.Profile, store *store.Store) (*Server, error) {
	s := &Server{
		Store:   store,
		Profile: profile,
	}

	mux := http.NewServeMux()
	// Resolve the client address once per request, before anything that keys
	// on it: rate limits, session records, and the file server.
	clientIPResolver, err := clientip.ParseTrustedProxies(profile.TrustedProxies)
	if err != nil {
		return nil, errors.Wrap(err, "invalid trusted proxies")
	}

	instanceBasicSetting, err := s.getOrUpsertInstanceBasicSetting(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get instance basic setting")
	}

	secret := "usememos"
	if !profile.Demo {
		secret = instanceBasicSetting.SecretKey
	}
	s.Secret = secret

	// Register healthz endpoint. It reports ready only while the database
	// answers, so a load balancer stops routing to an instance that lost it.
	mux.Handle("/healthz", httphandler.GET(httphandler.Func(func(w http.ResponseWriter, r *http.Request) error {
		pingCtx, cancel := context.WithTimeout(r.Context(), healthzDatabaseTimeout)
		defer cancel()
		if err := s.Store.GetDriver().GetDB().PingContext(pingCtx); err != nil {
			slog.Warn("health check failed to reach the database", slog.String("error", err.Error()))
			return httphandler.Text(w, http.StatusServiceUnavailable, "Database unavailable.")
		}
		return httphandler.Text(w, http.StatusOK, "Service ready.")
	}), nil))

	apiService := api.NewAPIService(s.Secret, profile, store)
	s.apiService = apiService
	// The memory subsystem has its own SQLite database. Opening it never
	// touches the Memos schema, and a failure here would otherwise take down
	// ordinary memo serving, so it is opened eagerly and reported clearly.
	memoryDatabase, err := memory.OpenWithOptions(filepath.Join(profile.Data, "memory.db"), memory.OpenOptions{
		BackupBeforeMigrate: profile.BackupBeforeMigrate,
		BackupDir:           profile.BackupDir,
		BackupRetention:     profile.BackupRetention,
		AppVersion:          profile.Version,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to open memory database")
	}
	if _, err := memoryDatabase.EnsureDefaultSpace(ctx); err != nil {
		_ = memoryDatabase.Close()
		return nil, errors.Wrap(err, "failed to initialize memory database")
	}
	if err := memoryDatabase.EnsureProviderDefaults(ctx); err != nil {
		_ = memoryDatabase.Close()
		return nil, errors.Wrap(err, "failed to initialize memory providers")
	}
	// A job left RUNNING belongs to a process that died. It goes back to the
	// queue; the worker re-checks the source version before any provider call.
	if _, err := memoryDatabase.RequeueRunningJobs(ctx); err != nil {
		slog.Warn("could not requeue interrupted memory jobs", slog.String("error", err.Error()))
	}
	s.Memory = memoryDatabase
	apiService.Memory = memoryDatabase
	// The built-in engine is always available. An external engine is used only
	// when this process selected it explicitly; a broken selection falls back
	// to the built-in one instead of disabling memory altogether.
	coreEngine, err := engine.New(memoryDatabase)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build the memory engine")
	}
	apiService.MemoryEngine = coreEngine
	if external, hindsightErr := hindsight.FromEnvironment(); hindsightErr != nil {
		slog.Error("hindsight engine is selected but unusable; using the built-in engine", slog.String("error", hindsightErr.Error()))
	} else if external != nil {
		apiService.MemoryEngine = external
		slog.Info("memory recall and reflection use the hindsight engine", slog.String("engine", external.Name()))
	}
	// Jobs are queued regardless of whether a provider is configured, so an
	// install that turns AI on later processes what already exists.
	apiService.MemoryReconciler = reconcile.New(store, memoryDatabase, reconcile.Options{CreateJobs: true})
	// Tasks and calendar events are memos. Records written before that was
	// true get the memo they should have had, so every one of them exports.
	if err := apiService.BackfillPersonalRecordMemos(ctx); err != nil {
		return nil, errors.Wrap(err, "failed to backfill personal record memos")
	}

	apiHandler, err := apiService.NewHandler(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create API handler")
	}
	frontendService := frontend.NewFrontendService(profile, store)
	frontendService.Serve(ctx, mux, apiHandler)
	fileServerService := fileserver.NewFileServerService(s.Profile, s.Store, s.Secret)
	fileServerService.MemoExporter = apiService
	fileServerService.RateLimiter = apiService.RateLimiter
	fileServerService.RegisterRoutes(mux, apiHandler)
	// Preserve unclean-path routing without ServeMux's automatic redirects.
	fallback := frontendService.Handler(apiHandler)
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		frontend.SetCacheHeaders(w, r)
		routingRequest := httphandler.RoutingRequest(r)
		if path.Clean(routingRequest.URL.Path) != routingRequest.URL.Path && routingRequest.URL.Path != "/" {
			fallback.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, routingRequest)
	})
	s.handler = securityHeaders(httphandler.Recover(clientip.Middleware(clientIPResolver)(newCORSMiddleware(profile, mux)(httphandler.Compress(router)))))

	mcpService, err := mcp.NewMCPService(profile, s.handler)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create MCP service")
	}
	mcpService.RegisterRoutes(mux)

	return s, nil
}

func (s *Server) Start() error {
	var address, network string
	if len(s.Profile.UNIXSock) == 0 {
		address = fmt.Sprintf("%s:%d", s.Profile.Addr, s.Profile.Port)
		network = "tcp"
	} else {
		address = s.Profile.UNIXSock
		network = "unix"
	}
	listener, err := net.Listen(network, address)
	if err != nil {
		return errors.Wrap(err, "failed to listen")
	}

	if network == "unix" {
		if err := os.Chmod(address, 0660); err != nil {
			_ = listener.Close()
			return errors.Wrap(err, "failed to chmod socket")
		}
	}

	// All transports share the standard HTTP server.
	s.httpServer = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
	go func() {
		if err := s.httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			slog.Error("failed to start HTTP server", "error", err)
		}
	}()

	s.startBackgroundJobs()
	return nil
}

// startBackgroundJobs runs one-off data jobs that must not delay serving.
func (s *Server) startBackgroundJobs() {
	ctx, cancel := context.WithCancel(context.Background())
	s.backgroundCancel = cancel
	runner := memopayload.NewRunner(s.Store, s.apiService.MarkdownService)
	s.backgroundJobs.Go(func() {
		if err := runner.Backfill(ctx); err != nil && ctx.Err() == nil {
			slog.Error("failed to rebuild memo payloads; retrying on next start", slog.String("error", err.Error()))
		}
	})
	if s.apiService.MemoryReconciler != nil {
		s.backgroundJobs.Go(func() { s.reconcileMemory(ctx) })
	}
	if s.Memory != nil {
		embeddingSupervisor := workers.New(s.Memory, memory.ProviderKindEmbedding, func(gateway *provider.Gateway) workers.Runner {
			return embedding.New(s.Memory, gateway)
		})
		s.backgroundJobs.Go(func() { embeddingSupervisor.Run(ctx) })
		extractionSupervisor := workers.New(s.Memory, memory.ProviderKindExtraction, func(gateway *provider.Gateway) workers.Runner {
			return extraction.New(s.Memory, gateway)
		})
		s.backgroundJobs.Go(func() { extractionSupervisor.Run(ctx) })
		dreamSupervisor := workers.New(s.Memory, memory.ProviderKindDream, func(gateway *provider.Gateway) workers.Runner {
			return dreaming.New(s.Memory, gateway)
		})
		s.backgroundJobs.Go(func() { dreamSupervisor.Run(ctx) })
		s.backgroundJobs.Go(func() { dreaming.NewScheduler(s.Memory).Run(ctx) })
	}
}

// reconcileMemory projects Memos objects into memory.db in the background. The
// first pass runs at startup; later passes repair anything a write hook missed.
// It is deliberately slow and bounded so normal memo traffic keeps priority.
func (s *Server) reconcileMemory(ctx context.Context) {
	run := func() {
		runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		result, err := s.apiService.MemoryReconciler.ReconcileAll(runCtx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("memory reconciliation failed", slog.String("error", err.Error()))
			}
			return
		}
		if result.Changed > 0 || result.Deleted > 0 || result.Failed > 0 || result.Repaired > 0 {
			slog.Info("memory reconciliation finished",
				slog.Int("projected", result.Projected),
				slog.Int("changed", result.Changed),
				slog.Int("deleted", result.Deleted),
				slog.Int("failed", result.Failed),
				slog.Int("repaired", result.Repaired))
		}
	}
	run()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func (s *Server) stopBackgroundJobs() {
	if s.backgroundCancel != nil {
		s.backgroundCancel()
	}
	s.backgroundJobs.Wait()
}

func (s *Server) Shutdown(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, shutdownTimeout)
	defer cancel()

	slog.Info("server shutting down")

	s.closeLongLivedConnections()
	s.shutdownHTTPServer(ctx)
	s.apiService.CloseUploads()
	s.stopBackgroundJobs()

	if s.Memory != nil {
		if err := s.Memory.Close(); err != nil {
			slog.Error("failed to close memory database", slog.String("error", err.Error()))
		}
	}

	// Close database connection.
	if err := s.Store.Close(); err != nil {
		slog.Error("failed to close database", slog.String("error", err.Error()))
	}

	slog.Info("memos stopped properly")
}

func (s *Server) closeLongLivedConnections() {
	// Long-lived SSE requests do not finish on their own during http.Server.Shutdown.
	s.apiService.SSEHub.Close()
}

func (s *Server) shutdownHTTPServer(ctx context.Context) {
	if s.httpServer == nil {
		return
	}
	if err := s.httpServer.Shutdown(ctx); err != nil {
		slog.Error("failed to shutdown server", slog.String("error", err.Error()))
		if closeErr := s.httpServer.Close(); closeErr != nil && closeErr != http.ErrServerClosed {
			slog.Error("failed to close server", slog.String("error", closeErr.Error()))
		}
	}
}

func (s *Server) getOrUpsertInstanceBasicSetting(ctx context.Context) (*storepb.InstanceBasicSetting, error) {
	instanceBasicSetting, err := s.Store.GetInstanceBasicSetting(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get instance basic setting")
	}
	modified := false
	if instanceBasicSetting.SecretKey == "" {
		instanceBasicSetting.SecretKey = uuid.NewV4().String()
		modified = true
	}
	if modified {
		instanceSetting, err := s.Store.UpsertInstanceSetting(ctx, &storepb.InstanceSetting{
			Key:   storepb.InstanceSettingKey_BASIC,
			Value: &storepb.InstanceSetting_BasicSetting{BasicSetting: instanceBasicSetting},
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to upsert instance setting")
		}
		instanceBasicSetting = instanceSetting.GetBasicSetting()
	}
	return instanceBasicSetting, nil
}
