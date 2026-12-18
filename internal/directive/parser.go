// Package directive parses `#ORVIX ...` preprocessor directives from a script.
package directive

import (
	"bufio"
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/cemc-oper/orvix/internal/log"
	"github.com/cemc-oper/orvix/spec/jobspec"
)

// Marker is the prefix that identifies an orvix directive line.
const Marker = "#ORVIX"

// Directive is one parsed `#ORVIX key=value` (or bare `#ORVIX key`) line.
// Conditional directives carry ConditionKey/ConditionValue (e.g. scheduler=slurm).
// Empty ConditionKey means unconditional.
type Directive struct {
	Key            string
	Value          string
	HasEquals      bool // distinguishes bare flags from empty assignments
	Line           int
	ConditionKey   string // e.g. "scheduler"; empty means unconditional
	ConditionValue string // e.g. "slurm"
}

// KnownDirectives holds the argument rules for supported script keys.
var KnownDirectives = jobspec.DirectiveRules()

// Set is the parsed collection of known directives, indexed by key for quick lookup.
type Set struct {
	Items []Directive
	byKey map[string]string
}

// Get returns the value for a key, or empty string if absent.
func (s *Set) Get(key string) string {
	if s == nil {
		return ""
	}
	return s.byKey[key]
}

// Has reports whether a directive with the given key was set.
func (s *Set) Has(key string) bool {
	if s == nil {
		return false
	}
	_, ok := s.byKey[key]
	return ok
}

// GetOK returns the value for a key together with an ok flag.
// If the key is absent, it returns ("", false).
func (s *Set) GetOK(key string) (string, bool) {
	if s == nil {
		return "", false
	}
	v, ok := s.byKey[key]
	return v, ok
}

// Scheduler returns the scheduler= value, defaulting to "local".
func (s *Set) Scheduler() string {
	v := s.Get("scheduler")
	if v == "" {
		return "local"
	}
	return v
}

// IsDirectiveLine reports whether a raw script line is an `#ORVIX ...` directive.
// Leading whitespace before #ORVIX is allowed; #ORVIX must be followed by
// whitespace or end-of-line so that `#ORVIXFOO` is not mistaken for a directive.
func IsDirectiveLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, Marker) {
		return false
	}
	rest := trimmed[len(Marker):]
	return rest == "" || rest[0] == ' ' || rest[0] == '\t'
}

// Parse extracts `#ORVIX ...` directives from a script header using the
// scheduler specified in the script (defaulting to "local"). It is a
// convenience wrapper for ParseWithOverride with an empty override.
func Parse(src []byte) (*Set, error) {
	return ParseWithOverride(src, "")
}

// ParseWithOverride extracts directives and resolves conditional filtering using
// schedulerOverride when non-empty, otherwise falling back to the script's own
// scheduler= directive. The override value is also written into the returned
// Set so that Scheduler() and downstream consumers see the overridden value.
func ParseWithOverride(src []byte, schedulerOverride string) (*Set, error) {
	scanner := bufio.NewScanner(bytes.NewReader(src))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var raw []Directive

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "#") {
			break
		}
		if !strings.HasPrefix(trimmed, Marker) {
			continue
		}
		rest := trimmed[len(Marker):]
		if rest == "" {
			continue
		}
		if rest[0] != ' ' && rest[0] != '\t' {
			// e.g. "#ORVIXFOO" — not our directive.
			continue
		}
		body := strings.TrimSpace(rest)
		if body == "" {
			continue
		}
		if strings.HasPrefix(body, "[") && !strings.Contains(body, "]") {
			return nil, fmt.Errorf("line %d: unclosed [ in condition", lineNo)
		}

		condKey, condValue, body := splitCondition(body)
		if body == "" {
			continue
		}

		dir, err := parseDirective(body)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		dir.Line = lineNo
		dir.ConditionKey = condKey
		dir.ConditionValue = condValue
		raw = append(raw, dir)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	log.Debugf("[directive] parsed %d raw directive line(s)", len(raw))

	// Resolve the selector once. Later or conditional scheduler declarations
	// must never change the backend after the conditions have been evaluated.
	set := &Set{byKey: make(map[string]string)}
	sched := schedulerOverride
	selectorLine := 0
	if sched != "" {
		if !slices.Contains(KnownDirectives["scheduler"].Enum, sched) {
			return nil, fmt.Errorf("--scheduler: unknown scheduler %q", sched)
		}
		set.Items = append(set.Items, Directive{Key: "scheduler", Value: sched, HasEquals: true})
		set.byKey["scheduler"] = sched
	} else {
		sched = "local"
		for _, dir := range raw {
			if dir.Key == "scheduler" && dir.ConditionKey == "" {
				if err := dir.validate(KnownDirectives["scheduler"]); err != nil {
					return nil, err
				}
				sched, selectorLine = dir.Value, dir.Line
				break
			}
		}
	}
	log.Debugf("[directive] effective scheduler: %s", sched)

	for _, dir := range raw {
		if dir.Key == "scheduler" && dir.Line != selectorLine {
			continue
		}
		if dir.ConditionKey != "" && (dir.ConditionKey != "scheduler" || dir.ConditionValue != sched) {
			continue
		}
		rule, known := KnownDirectives[dir.Key]
		if !known {
			log.Debugf("[directive] dropping unknown directive: %s", dir.Key)
			continue
		}
		// Drop placeholders before recording or overriding a value. A bare
		// flag also has an empty Value but remains an active declaration.
		if dir.HasEquals && rule.Empty == "omit" && strings.TrimSpace(dir.Value) == "" {
			continue
		}
		if dir.Key != "scheduler" {
			if err := dir.validate(rule); err != nil {
				return nil, err
			}
		}
		set.Items = append(set.Items, dir)
		set.byKey[dir.Key] = dir.Value
	}
	log.Debugf("[directive] %d directive(s) after filtering", len(set.Items))
	return set, nil
}

func (d Directive) validate(rule jobspec.DirectiveRule) error {
	value := strings.TrimSpace(d.Value)
	switch {
	case !d.HasEquals && rule.Argument == "required":
		return fmt.Errorf("line %d: %s requires a value (use %s=value)", d.Line, d.Key, d.Key)
	case value == "" && rule.Empty == "error":
		return fmt.Errorf("line %d: %s cannot be empty", d.Line, d.Key)
	case d.Key == "requeue" && value != "" && !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false"):
		return fmt.Errorf("line %d: %s must be true or false", d.Line, d.Key)
	case len(rule.Enum) != 0 && !slices.Contains(rule.Enum, d.Value):
		return fmt.Errorf("line %d: %s must be one of %s", d.Line, d.Key, strings.Join(rule.Enum, ", "))
	}
	return nil
}

// splitCondition checks if a directive body starts with `[key=value]`.
// If so, it returns (key, value, remaining_body).
// Otherwise it returns ("", "", body).
func splitCondition(body string) (condKey, condValue, rest string) {
	if !strings.HasPrefix(body, "[") {
		return "", "", body
	}
	close := strings.IndexByte(body, ']')
	if close < 0 {
		return "", "", body
	}
	inner := body[1:close]
	rest = strings.TrimSpace(body[close+1:])

	eq := strings.IndexByte(inner, '=')
	if eq < 0 {
		// No = inside brackets: not a valid condition, treat as normal body
		return "", "", body
	}
	return inner[:eq], inner[eq+1:], rest
}

func parseDirective(body string) (Directive, error) {
	tokens, err := tokenize(body)
	if err != nil {
		return Directive{}, err
	}
	if len(tokens) == 0 {
		return Directive{}, fmt.Errorf("empty directive")
	}
	first := tokens[0]

	if eq := strings.IndexByte(first, '='); eq >= 0 {
		if eq == 0 {
			return Directive{}, fmt.Errorf("empty key in %q", body)
		}
		key := first[:eq]
		value := first[eq+1:]
		if len(tokens) > 1 {
			value = value + " " + strings.Join(tokens[1:], " ")
		}
		return Directive{Key: key, Value: value, HasEquals: true}, nil
	}

	// Bare key: must be the only token.
	if len(tokens) > 1 {
		return Directive{}, fmt.Errorf("expected key=value or bare key, got %q", body)
	}
	return Directive{Key: first, Value: ""}, nil
}

// tokenize splits a directive body into whitespace-separated tokens, honoring
// "..." and '...' quoting. No escape processing or env expansion.
func tokenize(s string) ([]string, error) {
	var (
		tokens  []string
		cur     strings.Builder
		inQuote byte
	)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			if c == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case ' ', '\t':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if inQuote != 0 {
		return nil, fmt.Errorf("unterminated %c-quote", inQuote)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}
