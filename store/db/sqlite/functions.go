// Package sqlite provides SQLite driver implementation with custom functions.
// Custom functions are registered globally on first use to extend SQLite's
// limited ASCII-only text operations with proper Unicode support.
package sqlite

import (
	"database/sql/driver"
	"errors"
	"regexp"
	"sync"
	"sync/atomic"

	"golang.org/x/text/cases"
	msqlite "modernc.org/sqlite"

	"github.com/usememos/memos/internal/contentcodec"
)

var (
	registerUnicodeLowerOnce sync.Once
	registerUnicodeLowerErr  error
	// unicodeFold provides Unicode case folding for case-insensitive comparisons.
	// It's safe to use concurrently and reused across all function calls.
	unicodeFold = cases.Fold()
)

// ensureUnicodeLowerRegistered registers the memos_unicode_lower custom function
// with SQLite. This function provides proper Unicode case folding for case-insensitive
// text comparisons, overcoming modernc.org/sqlite's lack of ICU extension.
//
// The function is registered once globally and is safe to call multiple times.
func ensureUnicodeLowerRegistered() error {
	registerUnicodeLowerOnce.Do(func() {
		registerUnicodeLowerErr = msqlite.RegisterScalarFunction("memos_unicode_lower", 1, func(_ *msqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) == 0 || args[0] == nil {
				return nil, nil
			}
			switch v := args[0].(type) {
			case string:
				return unicodeFold.String(v), nil
			case []byte:
				return unicodeFold.String(string(v)), nil
			default:
				return v, nil
			}
		})
	})
	return registerUnicodeLowerErr
}

var (
	registerRegexpOnce sync.Once
	registerRegexpErr  error
	// regexpCache memoizes compiled patterns; keys are pattern strings.
	regexpCache sync.Map
	// regexpCacheSize counts cached patterns so a stream of distinct
	// attacker-chosen patterns cannot grow the cache without bound.
	regexpCacheSize atomic.Int64
)

// maxRegexpCacheEntries caps the compiled-pattern cache. When it is full the
// cache is cleared rather than evicted entry by entry; recompiling a pattern
// is cheap next to letting the cache grow unbounded.
const maxRegexpCacheEntries = 256

// ensureRegexpRegistered registers a Go-backed `regexp(pattern, value)` scalar
// function so SQLite's `value REGEXP pattern` operator works (modernc.org/sqlite
// has no built-in implementation). Patterns use Go's RE2 syntax. Registered once
// globally; safe to call multiple times.
func ensureRegexpRegistered() error {
	registerRegexpOnce.Do(func() {
		registerRegexpErr = msqlite.RegisterScalarFunction("regexp", 2, func(_ *msqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) != 2 || args[0] == nil || args[1] == nil {
				return int64(0), nil
			}
			pattern, ok := args[0].(string)
			if !ok {
				return nil, errors.New("regexp pattern must be a string")
			}
			var value string
			switch v := args[1].(type) {
			case string:
				value = v
			case []byte:
				value = string(v)
			default:
				return int64(0), nil
			}
			re, err := compileRegexp(pattern)
			if err != nil {
				return nil, err
			}
			if re.MatchString(value) {
				return int64(1), nil
			}
			return int64(0), nil
		})
	})
	return registerRegexpErr
}

var (
	registerContentTextOnce sync.Once
	registerContentTextErr  error
)

// ensureContentTextRegistered registers memos_content_text, which returns the
// plain text of a memo content value whether it was stored compressed or not.
// SQL filters over content (LIKE, REGEXP, LENGTH) use it, so search keeps
// working when memo content compression is enabled. Values written before the
// codec existed have no envelope and pass through unchanged.
func ensureContentTextRegistered() error {
	registerContentTextOnce.Do(func() {
		registerContentTextErr = msqlite.RegisterScalarFunction("memos_content_text", 1, func(_ *msqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if len(args) == 0 || args[0] == nil {
				return nil, nil
			}
			var stored []byte
			switch v := args[0].(type) {
			case string:
				stored = []byte(v)
			case []byte:
				stored = v
			default:
				return v, nil
			}
			raw, err := contentcodec.Decode(stored)
			if err != nil {
				// Keep the query running on a damaged value; callers that
				// need the error hit it when they scan the row.
				return string(stored), nil //nolint:nilerr // damaged values pass through by design
			}
			// Return TEXT, not []byte: SQLite does not compare a BLOB value
			// equal to a TEXT parameter, which would break content guards.
			return string(raw), nil
		})
	})
	return registerContentTextErr
}

// compileRegexp compiles and caches a RE2 pattern.
func compileRegexp(pattern string) (*regexp.Regexp, error) {
	if cached, ok := regexpCache.Load(pattern); ok {
		if re, ok := cached.(*regexp.Regexp); ok {
			return re, nil
		}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	if regexpCacheSize.Load() >= maxRegexpCacheEntries {
		regexpCache.Clear()
		regexpCacheSize.Store(0)
	}
	if _, loaded := regexpCache.LoadOrStore(pattern, re); !loaded {
		regexpCacheSize.Add(1)
	}
	return re, nil
}
