// Package sanitize removes sensitive values from text before it can reach an
// embedding model, an LLM, or the AI-visible part of the memory database.
//
// Detection is local and deterministic. It never asks a model whether
// something is sensitive, and it never sends the original text anywhere. The
// output keeps the surrounding sentence readable while replacing only the
// value:
//
//	"My Deutsche Bank IBAN is DE89 3704 0044 0532 0130 00."
//	"My Deutsche Bank IBAN is [IBAN]."
//
// A replacement is irreversible: it carries a type, not a reversible token, so
// the sanitized text cannot be used to reconstruct the original.
//
// Version is part of the sanitizer's contract. It is stored beside every
// sanitized hash, and bumping it makes existing sources reprocessable when
// detection improves.
package sanitize

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Version identifies this detector set and replacement scheme.
const Version = 1

// Detection is an aggregate count of one kind of sensitive value. Values
// themselves are never recorded.
type Detection struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// Result is sanitized text together with what was replaced.
type Result struct {
	Text       string
	Detections []Detection
	Version    int
}

// Placeholders used in sanitized text.
const (
	PlaceholderIBAN     = "[IBAN]"
	PlaceholderCard     = "[CARD]"
	PlaceholderJWT      = "[JWT]"
	PlaceholderPEM      = "[PEM_KEY]"
	PlaceholderAPIKey   = "[API_KEY]"
	PlaceholderSecret   = "[SECRET]"
	PlaceholderRedacted = "[REDACTED]"
)

// Detection kinds.
const (
	KindIBAN   = "IBAN"
	KindCard   = "CARD"
	KindJWT    = "JWT"
	KindPEM    = "PEM_KEY"
	KindAPIKey = "API_KEY"
	KindSecret = "SECRET"
)

// Sanitizer applies an ordered set of local detectors. Create one with New and
// reuse it; it is immutable after construction and safe for concurrent use.
type Sanitizer struct {
	rules  []rule
	custom []customRule
}

type rule struct {
	kind        string
	pattern     *regexp.Regexp
	placeholder string
	validate    func(string) bool
}

type customRule struct {
	kind        string
	pattern     *regexp.Regexp
	placeholder string
}

// Option customizes a Sanitizer.
type Option func(*Sanitizer)

// WithPattern adds a local detector for a deployment-specific format. The
// placeholder is derived from kind, for example kind "employee_id" replaces a
// match with [EMPLOYEE_ID]. Patterns are applied after the built-in detectors.
func WithPattern(kind string, pattern *regexp.Regexp) Option {
	return func(s *Sanitizer) {
		if pattern == nil || kind == "" {
			return
		}
		s.custom = append(s.custom, customRule{
			kind:        kind,
			pattern:     pattern,
			placeholder: "[" + strings.ToUpper(kind) + "]",
		})
	}
}

// New builds the default sanitizer. The order is specific formats first,
// broad assignments last, so a JWT inside "token: ..." is reported as a JWT
// rather than swallowed as an unnamed secret.
func New(options ...Option) *Sanitizer {
	s := &Sanitizer{
		rules: []rule{
			{
				kind:        KindPEM,
				pattern:     regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
				placeholder: PlaceholderPEM,
			},
			{
				kind:        KindJWT,
				pattern:     regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
				placeholder: PlaceholderJWT,
			},
			{
				kind:        KindAPIKey,
				pattern:     regexp.MustCompile(`\b(?:sk-ant-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9]{20,}|gh[pousr]_[A-Za-z0-9]{20,}|xox[abp]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35}|hf_[A-Za-z0-9]{20,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{20,}|pypi-[A-Za-z0-9_-]{20,})\b`),
				placeholder: PlaceholderAPIKey,
			},
			{
				kind:        KindIBAN,
				pattern:     regexp.MustCompile(`\b[A-Z]{2}[0-9]{2}(?:[ ]?[A-Z0-9]){11,30}\b`),
				placeholder: PlaceholderIBAN,
				validate:    validIBAN,
			},
			{
				kind:        KindCard,
				pattern:     regexp.MustCompile(`\b(?:[0-9][ -]?){12,18}[0-9]\b`),
				placeholder: PlaceholderCard,
				validate:    validCard,
			},
		},
	}
	for _, option := range options {
		option(s)
	}
	return s
}

// Sanitize returns the AI-visible representation of text.
func (s *Sanitizer) Sanitize(text string) Result {
	if text == "" {
		return Result{Text: "", Detections: []Detection{}, Version: Version}
	}
	counts := map[string]int{}
	out := text
	for _, r := range s.rules {
		out = r.pattern.ReplaceAllStringFunc(out, func(match string) string {
			if r.validate != nil && !r.validate(match) {
				return match
			}
			counts[r.kind]++
			return r.placeholder
		})
	}
	for _, c := range s.custom {
		out = c.pattern.ReplaceAllStringFunc(out, func(match string) string {
			if strings.TrimSpace(match) == "" {
				return match
			}
			counts[c.kind]++
			return c.placeholder
		})
	}
	out = s.redactBearer(out, counts)
	out = s.redactAssignments(out, counts)
	return Result{Text: out, Detections: detectionsFrom(counts), Version: Version}
}

var bearerPattern = regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9._~+/=-]{10,}`)

func (s *Sanitizer) redactBearer(text string, counts map[string]int) string {
	return bearerPattern.ReplaceAllStringFunc(text, func(match string) string {
		counts[KindSecret]++
		return "Bearer " + PlaceholderSecret
	})
}

// assignmentPattern matches "key: value" and "key=value" forms for names that
// almost always introduce a credential. The value is replaced, the key kept.
var assignmentPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|client[_-]?secret|private[_-]?key|authorization)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)

func (s *Sanitizer) redactAssignments(text string, counts map[string]int) string {
	matches := assignmentPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	var builder strings.Builder
	last := 0
	for _, m := range matches {
		value := text[m[6]:m[7]]
		unquoted := strings.Trim(value, `"'`)
		if unquoted == "" || isPlaceholder(unquoted) {
			continue
		}
		// "Authorization: Bearer <token>" is already reduced to
		// "Authorization: Bearer [SECRET]" by redactBearer; do not turn the
		// scheme word into a second placeholder.
		if strings.EqualFold(unquoted, "Bearer") && strings.HasPrefix(text[m[7]:], " "+PlaceholderSecret) {
			continue
		}
		counts[KindSecret]++
		builder.WriteString(text[last:m[6]])
		switch {
		case strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`):
			builder.WriteString(`"` + PlaceholderSecret + `"`)
		case strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'"):
			builder.WriteString("'" + PlaceholderSecret + "'")
		default:
			builder.WriteString(PlaceholderSecret)
		}
		last = m[7]
	}
	if last == 0 {
		return text
	}
	builder.WriteString(text[last:])
	return builder.String()
}

func isPlaceholder(value string) bool {
	if len(value) < 3 || !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return false
	}
	for _, r := range value[1 : len(value)-1] {
		if !(unicode.IsUpper(r) || unicode.IsDigit(r) || r == '_' || r == ':' || r == ' ') {
			return false
		}
	}
	return true
}

func detectionsFrom(counts map[string]int) []Detection {
	kinds := make([]string, 0, len(counts))
	for kind, count := range counts {
		if count > 0 {
			kinds = append(kinds, kind)
		}
	}
	sort.Strings(kinds)
	detections := make([]Detection, 0, len(kinds))
	for _, kind := range kinds {
		detections = append(detections, Detection{Kind: kind, Count: counts[kind]})
	}
	return detections
}

// validIBAN validates the ISO 13616 check digits: move the first four
// characters to the end, convert letters to numbers, and require mod 97 == 1.
// The checksum makes a false positive on ordinary prose vanishingly unlikely.
func validIBAN(candidate string) bool {
	compact := strings.ToUpper(strings.Join(strings.Fields(candidate), ""))
	if len(compact) < 15 || len(compact) > 34 {
		return false
	}
	for i, r := range compact {
		if i < 2 {
			if r < 'A' || r > 'Z' {
				return false
			}
			continue
		}
		if i < 4 {
			if r < '0' || r > '9' {
				return false
			}
			continue
		}
		if !((r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	rearranged := compact[4:] + compact[:4]
	var remainder int
	for _, r := range rearranged {
		var digits string
		if r >= '0' && r <= '9' {
			digits = string(r)
		} else {
			digits = strconv.Itoa(int(r-'A') + 10)
		}
		for _, digit := range digits {
			remainder = (remainder*10 + int(digit-'0')) % 97
		}
	}
	return remainder == 1
}

// validCard requires the Luhn checksum and a card-network prefix. Luhn alone
// accepts roughly one in ten random digit strings, which would redact order
// numbers; the prefix check keeps ordinary numbers readable.
func validCard(candidate string) bool {
	digits := make([]byte, 0, len(candidate))
	for i := 0; i < len(candidate); i++ {
		ch := candidate[i]
		if ch >= '0' && ch <= '9' {
			digits = append(digits, ch)
		}
	}
	if len(digits) < 13 || len(digits) > 19 || !knownCardPrefix(string(digits)) {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		value := int(digits[i] - '0')
		if double {
			value *= 2
			if value > 9 {
				value -= 9
			}
		}
		sum += value
		double = !double
	}
	return sum%10 == 0
}

func knownCardPrefix(digits string) bool {
	switch {
	case strings.HasPrefix(digits, "4"):
		return true
	case strings.HasPrefix(digits, "34"), strings.HasPrefix(digits, "37"):
		return true
	case strings.HasPrefix(digits, "51"), strings.HasPrefix(digits, "52"),
		strings.HasPrefix(digits, "53"), strings.HasPrefix(digits, "54"),
		strings.HasPrefix(digits, "55"):
		return true
	case strings.HasPrefix(digits, "6011"), strings.HasPrefix(digits, "65"):
		return true
	case strings.HasPrefix(digits, "35"):
		return true
	case strings.HasPrefix(digits, "30"), strings.HasPrefix(digits, "36"),
		strings.HasPrefix(digits, "38"), strings.HasPrefix(digits, "39"):
		return true
	}
	return false
}
