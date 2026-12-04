package fileserver

import (
	"context"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/usememos/memos/core/access"
	"github.com/usememos/memos/core/memoexport"
	"github.com/usememos/memos/filter"
	"github.com/usememos/memos/internal/httphandler"
	"github.com/usememos/memos/internal/ratelimit"
	"github.com/usememos/memos/store"
)

// memoExportRoute downloads one user's Memos export file. The identifier is
// the username, as for avatars.
const memoExportRoute = "/file/users/{identifier}/export"

// MemoExporter writes one user's Memos export file. The API service
// implements it; the file server owns the HTTP side of an export so the
// archive streams to the client instead of being held in memory.
type MemoExporter interface {
	WriteMemoExport(ctx context.Context, user *store.User, w io.Writer, exportTime time.Time, options ...memoexport.ExportOptions) error
}

// serveMemoExport streams a user's Memos export file to that user or to an
// instance administrator. Only one export runs at a time; a second request is
// refused with 429. HEAD runs every check and answers with the headers alone,
// so a client can learn about a refusal before the browser starts a download.
//
// The archive carries the user's whole account by default. Two optional query
// parameters narrow it to a selection, using the same record layout:
//
//	ids=<uid>,<uid>   only those memos, which must belong to the user
//	filter=<expr>     only memos matching a memo-list filter expression
//
// A selection is still a valid archive that any Memos reader imports. It
// carries no derived memory bundle.
//
// An archive carries the user's memory bundle too. The optional vectors=1
// query adds chunks and vectors, which are rebuildable and only usable when
// the destination uses the same embedding provider. attachments=0 leaves the
// media out and writes the notes only.
func (s *FileServerService) serveMemoExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if s.MemoExporter == nil {
		return &httphandler.Error{Code: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound)}
	}
	setSecurityHeaders(w)
	w.Header().Set("Cache-Control", privateAttachmentCacheControl)

	caller, err := s.getCurrentUser(ctx, r)
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get current user", Cause: err}
	}
	if caller == nil {
		return &httphandler.Error{Code: http.StatusUnauthorized, Message: "unauthorized access"}
	}
	identifier := r.PathValue("identifier")
	user, err := s.Store.GetUser(ctx, &store.FindUser{Username: &identifier})
	if err != nil {
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to get user", Cause: err}
	}
	if user == nil {
		return &httphandler.Error{Code: http.StatusNotFound, Message: "user not found"}
	}
	// Exporting someone else's account is an administrator's recovery
	// operation. Exporting your own is portability, and every person may do
	// it without an administrator.
	if caller.ID != user.ID && !access.IsInstanceAdmin(caller) {
		return &httphandler.Error{Code: http.StatusForbidden, Message: "forbidden access"}
	}

	options, err := memoExportOptions(ctx, r)
	if err != nil {
		return err
	}
	preflight := r.Method == http.MethodHead
	if err := s.admitMemoExport(w, caller, preflight); err != nil {
		return err
	}
	if !preflight {
		defer s.memoExportSemaphore.Release(1)
	}

	exportTime := time.Now().UTC().Truncate(time.Second)
	w.Header().Set("Content-Type", memoexport.MediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": memoExportFilename(user.Username, exportTime)}))
	if preflight {
		w.WriteHeader(http.StatusOK)
		return nil
	}

	body := &commitOnWrite{ResponseWriter: w}
	if err := s.MemoExporter.WriteMemoExport(ctx, user, body, exportTime, options); err != nil {
		// Before the first byte this becomes a JSON 500, which the handler
		// wrapper logs and strips the archive headers from. After it, the
		// response is already committed and the client receives a truncated
		// archive, which the wrapper leaves alone, so that case is logged here.
		if body.committed && ctx.Err() == nil {
			slog.Error("memo export failed", slog.Int("user", int(user.ID)), slog.Int("caller", int(caller.ID)), slog.Any("error", err))
		}
		return &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to export memos", Cause: err}
	}
	return nil
}

// memoExportOptions reads the export's optional narrowing parameters and
// validates the filter before the response starts, so a typo is a 400 rather
// than a truncated download. A present but empty ids parameter is rejected:
// silently exporting the whole account when the caller meant to select a few
// memos is the dangerous direction.
func memoExportOptions(ctx context.Context, r *http.Request) (memoexport.ExportOptions, error) {
	query := r.URL.Query()
	options := memoexport.ExportOptions{
		IncludeMemoryVectors: query.Get("vectors") == "1",
		// attachments=0 writes notes only: a valid archive with no media,
		// which is the small export for text recovery or archiving.
		ExcludeAttachments: query.Get("attachments") == "0",
	}
	if raw, present := query["ids"]; present {
		seen := make(map[string]struct{})
		for _, value := range raw {
			for uid := range strings.SplitSeq(value, ",") {
				uid = strings.TrimSpace(uid)
				if uid == "" {
					continue
				}
				if _, duplicate := seen[uid]; duplicate {
					continue
				}
				seen[uid] = struct{}{}
				options.MemoUIDs = append(options.MemoUIDs, uid)
			}
		}
		if len(options.MemoUIDs) == 0 {
			return options, &httphandler.Error{Code: http.StatusBadRequest, Message: "ids must name at least one memo"}
		}
	}
	options.Filter = strings.TrimSpace(query.Get("filter"))
	if options.Filter != "" {
		engine, err := filter.DefaultEngine()
		if err != nil {
			return options, &httphandler.Error{Code: http.StatusInternalServerError, Message: "failed to prepare memo export", Cause: err}
		}
		if _, err := engine.CompileToStatement(ctx, options.Filter, filter.RenderOptions{Dialect: filter.DialectSQLite}); err != nil {
			return options, &httphandler.Error{Code: http.StatusBadRequest, Message: "invalid filter expression", Cause: err}
		}
	}
	return options, nil
}

// admitMemoExport charges the caller's archive budget and takes the export
// lock. A preflight only looks: it consumes no budget and releases the lock at
// once, so it reports what a GET would meet without doing its work.
func (s *FileServerService) admitMemoExport(w http.ResponseWriter, caller *store.User, preflight bool) error {
	key := strconv.Itoa(int(caller.ID))
	if s.RateLimiter != nil {
		var decision ratelimit.Decision
		if preflight {
			decision = s.RateLimiter.Allowed(ratelimit.ScopeArchiveUser, key, 1)
		} else {
			decision = s.RateLimiter.Consume(ratelimit.ScopeArchiveUser, key, 1)
		}
		if !decision.Allowed {
			w.Header().Set("Retry-After", strconv.Itoa(max(int(math.Ceil(decision.RetryAfter.Seconds())), 1)))
			return &httphandler.Error{Code: http.StatusTooManyRequests, Message: "too many exports, try again later"}
		}
	}
	if !s.memoExportSemaphore.TryAcquire(1) {
		if s.RateLimiter != nil && !preflight {
			s.RateLimiter.Refund(ratelimit.ScopeArchiveUser, key, 1)
		}
		return &httphandler.Error{Code: http.StatusTooManyRequests, Message: "another export is running, try again later"}
	}
	if preflight {
		s.memoExportSemaphore.Release(1)
	}
	return nil
}

// memoExportFilename is memos-export-<username>-<YYYYMMDDTHHMMSSZ>.zip, the
// name the export format document specifies.
func memoExportFilename(username string, exportTime time.Time) string {
	return "memos-export-" + memoexport.SafeFilename(username) + "-" + exportTime.UTC().Format("20060102T150405Z") + ".zip"
}

// commitOnWrite records whether any byte reached the client, so a failure
// can be reported as an error response only while that is still possible.
type commitOnWrite struct {
	http.ResponseWriter
	committed bool
}

func (c *commitOnWrite) Write(p []byte) (int, error) {
	c.committed = true
	return c.ResponseWriter.Write(p)
}
