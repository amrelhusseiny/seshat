// Package retrieval answers memory searches by fusing three independent
// rankings: exact substring matches, SQLite FTS5/BM25, and vector similarity.
//
// The vector ranking is optional. A disabled or failing provider degrades the
// result to exact and full-text search; it never fails the query, and no
// embedding is required to find an exact identifier such as an IP address, a
// CVE or an account id.
package retrieval

import (
	"context"
	"database/sql"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/pkg/errors"

	"github.com/usememos/memos/core/memory"
	"github.com/usememos/memos/core/memory/provider"
)

// rrfK is the reciprocal-rank-fusion constant. It keeps a single very strong
// rank from dominating every other signal while still preferring consensus.
const rrfK = 60

// maxCandidates bounds each ranking list. Personal instances have thousands of
// chunks at most; the bound keeps one broad query from scanning without limit.
const maxCandidates = 200

// Searcher runs hybrid searches over the sanitized chunks of active sources.
type Searcher struct {
	db      *memory.Database
	gateway *provider.Gateway
}

// New builds a searcher. A nil gateway disables the vector ranking.
func New(db *memory.Database, gateway *provider.Gateway) *Searcher {
	return &Searcher{db: db, gateway: gateway}
}

// Request selects a search.
type Request struct {
	// Query is the user's text. It is never stored.
	Query string
	// Kinds restricts the result to these source kinds. Empty means all.
	Kinds []memory.SourceKind
	// SpaceUID restricts the result to one memory space.
	SpaceUID string
	// CreatorID restricts the result to one user's sources.
	CreatorID *int32
	// Limit is the page size. Zero selects DefaultLimit.
	Limit int
	// Offset skips earlier fused hits.
	Offset int
}

// DefaultLimit is the page size a request without one gets.
const DefaultLimit = 20

// MaxLimit caps a page size.
const MaxLimit = 100

// Hit is one matching chunk with the rankings that found it.
type Hit struct {
	SourceKind   memory.SourceKind
	SourceUID    string
	SpaceUID     string
	CreatorID    int32
	ChunkID      int64
	Snippet      string
	Score        float64
	MatchedBy    []string
	UpdatedTs    int64
}

// Result is one page of fused hits.
type Result struct {
	Hits []Hit
	// Total counts fused hits before pagination.
	Total int
	// EmbeddingUsed reports whether the vector ranking contributed.
	EmbeddingUsed bool
	// EmbeddingErrorCode is set when the vector ranking was skipped because the
	// provider failed. The search itself still succeeded.
	EmbeddingErrorCode string
}

type candidate struct {
	chunkID    int64
	text       string
	kind       memory.SourceKind
	sourceUID  string
	spaceUID   string
	creatorID  int32
	updatedTs  int64
}

// Search runs the rankings and fuses them with reciprocal rank fusion.
func (s *Searcher) Search(ctx context.Context, request Request) (*Result, error) {
	query := strings.TrimSpace(request.Query)
	limit := request.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	result := &Result{Hits: []Hit{}}
	if query == "" {
		return result, nil
	}

	exact, err := s.exactMatches(ctx, request, query)
	if err != nil {
		return nil, err
	}
	fts, err := s.fullTextMatches(ctx, request, query)
	if err != nil {
		return nil, err
	}
	vector, embeddingErr := s.vectorMatches(ctx, request, query)
	if embeddingErr != nil {
		result.EmbeddingErrorCode = string(provider.CodeOf(embeddingErr))
	}
	result.EmbeddingUsed = vector != nil

	weights := map[string]float64{"exact": 3, "fts": 1, "vector": 1}
	if looksExact(query) {
		// An identifier must not lose to a semantically nearby passage.
		weights["exact"] = 40
	}

	scores := map[int64]float64{}
	matched := map[int64][]string{}
	meta := map[int64]candidate{}
	add := func(name string, entries []candidate) {
		for rank, entry := range entries {
			meta[entry.chunkID] = entry
			scores[entry.chunkID] += weights[name] / float64(rrfK+rank+1)
			if !contains(matched[entry.chunkID], name) {
				matched[entry.chunkID] = append(matched[entry.chunkID], name)
			}
		}
	}
	add("exact", exact)
	add("fts", fts)
	add("vector", vector)

	all := make([]Hit, 0, len(scores))
	for chunkID, score := range scores {
		entry := meta[chunkID]
		all = append(all, Hit{
			SourceKind: entry.kind,
			SourceUID:  entry.sourceUID,
			SpaceUID:   entry.spaceUID,
			CreatorID:  entry.creatorID,
			ChunkID:    chunkID,
			Snippet:    snippet(entry.text, query),
			Score:      score,
			MatchedBy:  matched[chunkID],
			UpdatedTs:  entry.updatedTs,
		})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		if all[i].UpdatedTs != all[j].UpdatedTs {
			return all[i].UpdatedTs > all[j].UpdatedTs
		}
		return all[i].ChunkID < all[j].ChunkID
	})
	result.Total = len(all)
	if request.Offset >= len(all) {
		return result, nil
	}
	end := min(request.Offset+limit, len(all))
	result.Hits = all[request.Offset:end]
	return result, nil
}

func (s *Searcher) exactMatches(ctx context.Context, request Request, query string) ([]candidate, error) {
	where, args := searchFilters(request, "s")
	args = append([]any{query}, args...)
	rows, err := s.db.DB().QueryContext(ctx, `
SELECT c.id, c.text, s.kind, s.source_uid, sp.uid, s.creator_id, s.updated_ts
FROM chunk c
JOIN source s ON s.id = c.source_id
JOIN memory_space sp ON sp.id = s.space_id
WHERE s.status = 'active' AND s.include_in_memory = 1
  AND instr(lower(c.text), lower(?)) > 0`+where+`
ORDER BY s.updated_ts DESC, c.id
LIMIT ?`, append(args, maxCandidates)...)
	if err != nil {
		return nil, errors.Wrap(err, "exact memory search")
	}
	return scanCandidates(rows)
}

func (s *Searcher) fullTextMatches(ctx context.Context, request Request, query string) ([]candidate, error) {
	match := ftsQuery(query)
	if match == "" {
		return nil, nil
	}
	where, args := searchFilters(request, "s")
	args = append([]any{match}, args...)
	rows, err := s.db.DB().QueryContext(ctx, `
SELECT c.id, c.text, s.kind, s.source_uid, sp.uid, s.creator_id, s.updated_ts
FROM chunk_fts
JOIN chunk c ON c.id = chunk_fts.rowid
JOIN source s ON s.id = c.source_id
JOIN memory_space sp ON sp.id = s.space_id
WHERE chunk_fts MATCH ? AND s.status = 'active' AND s.include_in_memory = 1`+where+`
ORDER BY bm25(chunk_fts), c.id
LIMIT ?`, append(args, maxCandidates)...)
	if err != nil {
		return nil, errors.Wrap(err, "full-text memory search")
	}
	return scanCandidates(rows)
}

func (s *Searcher) vectorMatches(ctx context.Context, request Request, query string) ([]candidate, error) {
	if s.gateway == nil {
		return nil, nil
	}
	settings := s.gateway.Settings()
	embedded, err := s.gateway.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(embedded.Vectors) != 1 {
		return nil, nil
	}
	vector := embedded.Vectors[0]
	where, args := searchFilters(request, "s")
	args = append([]any{settings.Generation, settings.Provider, settings.Model, len(vector)}, args...)
	rows, err := s.db.DB().QueryContext(ctx, `
SELECT c.id, c.text, s.kind, s.source_uid, sp.uid, s.creator_id, s.updated_ts, e.vector
FROM embedding e
JOIN chunk c ON c.id = e.chunk_id
JOIN source s ON s.id = e.source_id
JOIN memory_space sp ON sp.id = s.space_id
WHERE e.generation = ? AND e.provider = ? AND e.model = ? AND e.dimensions = ?
  AND s.status = 'active' AND s.include_in_memory = 1`+where+`
LIMIT 5000`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "read memory vectors")
	}
	defer rows.Close()
	type scored struct {
		candidate candidate
		similarity float64
	}
	scoredHits := make([]scored, 0, 64)
	for rows.Next() {
		entry := candidate{}
		var kind string
		var encoded []byte
		if err := rows.Scan(&entry.chunkID, &entry.text, &kind, &entry.sourceUID, &entry.spaceUID,
			&entry.creatorID, &entry.updatedTs, &encoded); err != nil {
			return nil, errors.Wrap(err, "scan memory vector")
		}
		entry.kind = memory.SourceKind(kind)
		similarity := cosine(vector, memory.DecodeVector(encoded))
		if similarity <= 0 {
			continue
		}
		scoredHits = append(scoredHits, scored{candidate: entry, similarity: similarity})
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "read memory vectors")
	}
	sort.SliceStable(scoredHits, func(i, j int) bool {
		return scoredHits[i].similarity > scoredHits[j].similarity
	})
	if len(scoredHits) > maxCandidates {
		scoredHits = scoredHits[:maxCandidates]
	}
	hits := make([]candidate, 0, len(scoredHits))
	for _, hit := range scoredHits {
		hits = append(hits, hit.candidate)
	}
	return hits, nil
}

// searchFilters renders the structured filters shared by every ranking.
func searchFilters(request Request, alias string) (string, []any) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if len(request.Kinds) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(request.Kinds)), ",")
		clauses = append(clauses, alias+".kind IN ("+placeholders+")")
		for _, kind := range request.Kinds {
			args = append(args, kind)
		}
	}
	if request.SpaceUID != "" {
		clauses = append(clauses, "sp.uid = ?")
		args = append(args, request.SpaceUID)
	}
	if request.CreatorID != nil {
		clauses = append(clauses, alias+".creator_id = ?")
		args = append(args, *request.CreatorID)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " AND " + strings.Join(clauses, " AND "), args
}

func scanCandidates(rows *sql.Rows) ([]candidate, error) {
	defer rows.Close()
	hits := make([]candidate, 0, 32)
	for rows.Next() {
		entry := candidate{}
		var kind string
		if err := rows.Scan(&entry.chunkID, &entry.text, &kind, &entry.sourceUID, &entry.spaceUID,
			&entry.creatorID, &entry.updatedTs); err != nil {
			return nil, errors.Wrap(err, "scan memory search hit")
		}
		entry.kind = memory.SourceKind(kind)
		hits = append(hits, entry)
	}
	return hits, rows.Err()
}

var tokenPattern = regexp.MustCompile(`[\p{L}\p{N}_]+`)

// ftsQuery turns free text into a safe FTS5 expression. Every token is quoted,
// so user punctuation can never be read as FTS syntax, and tokens are ORed so
// a partial match still ranks.
func ftsQuery(query string) string {
	tokens := tokenPattern.FindAllString(query, 32)
	quoted := make([]string, 0, len(tokens))
	for _, token := range tokens {
		quoted = append(quoted, `"`+strings.ReplaceAll(token, `"`, `""`)+`"`)
	}
	return strings.Join(quoted, " OR ")
}

var exactPattern = regexp.MustCompile(`(?i)(\b\d{1,3}(\.\d{1,3}){3}\b|\bcve-\d{4}-\d+\b|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b[A-Z]{2,}-\d+\b|\b\d{6,}\b)`)

// looksExact reports whether the query is an identifier rather than prose.
func looksExact(query string) bool {
	return exactPattern.MatchString(query)
}

// cosine compares two vectors without assuming they are normalized.
func cosine(left, right []float32) float64 {
	if len(left) != len(right) || len(left) == 0 {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += float64(left[index]) * float64(right[index])
		leftNorm += float64(left[index]) * float64(left[index])
		rightNorm += float64(right[index]) * float64(right[index])
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / math.Sqrt(leftNorm*rightNorm)
}

// snippet returns a short window around the first query occurrence.
func snippet(text, query string) string {
	const width = 240
	runes := []rune(text)
	lowerText := strings.ToLower(text)
	lowerQuery := strings.ToLower(query)
	position := strings.Index(lowerText, lowerQuery)
	start := 0
	if position > 0 {
		// Convert the byte offset to a rune offset so the window stays valid.
		start = utf8.RuneCountInString(text[:position])
	}
	start = max(0, start-60)
	end := min(len(runes), start+width)
	if end-start < width {
		start = max(0, end-width)
	}
	result := string(runes[start:end])
	if start > 0 {
		result = "…" + result
	}
	if end < len(runes) {
		result += "…"
	}
	return result
}

func contains(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}
