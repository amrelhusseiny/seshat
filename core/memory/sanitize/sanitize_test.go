package sanitize

import (
	"regexp"
	"strings"
	"testing"
)

func TestSanitizeReplacesValidatedSecrets(t *testing.T) {
	t.Parallel()
	s := New()
	cases := []struct {
		name       string
		input      string
		want       string
		wantKind   string
		detections int
	}{
		{
			name:       "iban with spaces",
			input:      "My account is DE89 3704 0044 0532 0130 00 at Deutsche Bank.",
			want:       "My account is [IBAN] at Deutsche Bank.",
			wantKind:   KindIBAN,
			detections: 1,
		},
		{
			name:       "card",
			input:      "Card 4111 1111 1111 1111 expires soon.",
			want:       "Card [CARD] expires soon.",
			wantKind:   KindCard,
			detections: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := s.Sanitize(tc.input)
			if result.Text != tc.want {
				t.Fatalf("sanitized text = %q, want %q", result.Text, tc.want)
			}
			found := false
			for _, detection := range result.Detections {
				if detection.Kind == tc.wantKind && detection.Count == tc.detections {
					found = true
				}
			}
			if !found {
				t.Fatalf("detections = %+v, want %s x%d", result.Detections, tc.wantKind, tc.detections)
			}
		})
	}
}

func TestSanitizeRejectsInvalidChecksums(t *testing.T) {
	t.Parallel()
	s := New()
	for _, input := range []string{
		"Reference DE00 3704 0044 0532 0130 00 is not an IBAN.",
		"Order 1234 5678 9012 3456 is not a card.",
	} {
		result := s.Sanitize(input)
		if result.Text != input {
			t.Fatalf("sanitized %q to %q; a failed checksum must not be replaced", input, result.Text)
		}
		if len(result.Detections) != 0 {
			t.Fatalf("detections for %q = %+v, want none", input, result.Detections)
		}
	}
}

func TestSanitizeCoversKeysTokensAndAssignments(t *testing.T) {
	t.Parallel()
	s := New()
	cases := []struct {
		input string
		want  string
	}{
		{
			input: "Authorization: Bearer abcdefghijklmnopqrstuvwxyz",
			want:  "Authorization: Bearer [SECRET]",
		},
		{
			input: "token: super-secret-value",
			want:  "token: [SECRET]",
		},
		{
			input: `password="hunter2"`,
			want:  `password="[SECRET]"`,
		},
		{
			input: "key sk-ant-abcdefghijklmnopqrstuvwxyz0123456789",
			want:  "key [API_KEY]",
		},
	}
	for _, tc := range cases {
		result := s.Sanitize(tc.input)
		if result.Text != tc.want {
			t.Fatalf("sanitize(%q) = %q, want %q", tc.input, result.Text, tc.want)
		}
	}
}

func TestSanitizeJWTAndPEM(t *testing.T) {
	t.Parallel()
	s := New()
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U" // gitleaks:allow
	result := s.Sanitize("Use " + jwt + " now")
	if result.Text != "Use [JWT] now" {
		t.Fatalf("JWT sanitized to %q", result.Text)
	}
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIEow\n-----END RSA PRIVATE KEY-----"
	result = s.Sanitize("key:\n" + pem + "\nend")
	if strings.Contains(result.Text, "MIIEow") {
		t.Fatalf("PEM body survived sanitization: %q", result.Text)
	}
	if !strings.Contains(result.Text, PlaceholderPEM) {
		t.Fatalf("PEM placeholder missing: %q", result.Text)
	}
}

func TestSanitizeIsIdempotentAndLeavesProseAlone(t *testing.T) {
	t.Parallel()
	s := New()
	prose := "The design review is at 10:30 on 2026-12-01 in room ISF-FW1."
	result := s.Sanitize(prose)
	if result.Text != prose {
		t.Fatalf("ordinary prose changed to %q", result.Text)
	}
	if len(result.Detections) != 0 {
		t.Fatalf("ordinary prose produced detections %+v", result.Detections)
	}
	secret := "password: hunter2 and IBAN DE89370400440532013000"
	once := s.Sanitize(secret)
	twice := s.Sanitize(once.Text)
	if twice.Text != once.Text {
		t.Fatalf("sanitize is not idempotent: %q then %q", once.Text, twice.Text)
	}
}

func TestSanitizeCustomPattern(t *testing.T) {
	t.Parallel()
	s := New(WithPattern("employee_id", regexp.MustCompile(`\bEMP-[0-9]{6}\b`)))
	result := s.Sanitize("Owner EMP-123456 approved it.")
	if result.Text != "Owner [EMPLOYEE_ID] approved it." {
		t.Fatalf("custom pattern sanitized to %q", result.Text)
	}
}

func TestSanitizeCountsEveryOccurrence(t *testing.T) {
	t.Parallel()
	s := New()
	result := s.Sanitize("DE89370400440532013000 and DE89370400440532013000")
	if result.Text != "[IBAN] and [IBAN]" {
		t.Fatalf("text = %q", result.Text)
	}
	if len(result.Detections) != 1 || result.Detections[0].Count != 2 {
		t.Fatalf("detections = %+v, want IBAN x2", result.Detections)
	}
}
