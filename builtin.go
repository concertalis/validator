package validator

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"unicode/utf8"
)

// The built-in rule names are part of the public contract: a report names the
// rule that failed and a schema generator recognises the same spelling.
const (
	ruleRequired = "required"
	ruleLength   = "length"
	ruleRange    = "range"
	rulePattern  = "pattern"
	ruleEnum     = "enum"
)

// Required rejects an absent or null field and accepts a present zero value.
// It contributes no other rule: a supplied value passes.
func Required[T any](path FieldPath) Constraint[T] {
	return Constraint[T]{
		path: path,
		rule: func(T) error { return nil },
		spec: specification{
			name:     ruleRequired,
			message:  MessageRequired,
			groups:   []string{DefaultGroup},
			keywords: []string{"required"},
			required: true,
		},
	}
}

// Length checks the number of Unicode code points in a string value against
// inclusive bounds. Code points, not bytes, are what JSON Schema's minLength and
// maxLength count, so the same bounds mean the same thing to a generator and to
// this rule.
func Length[T ~string](path FieldPath, minLen, maxLen int) Constraint[T] {
	return Constraint[T]{
		path: path,
		rule: func(value T) error {
			length := utf8.RuneCountInString(string(value))
			if length < minLen || length > maxLen {
				return fmt.Errorf("length %d is outside [%d, %d]", length, minLen, maxLen)
			}
			return nil
		},
		spec: specification{
			name:     ruleLength,
			message:  MessageLength,
			groups:   []string{DefaultGroup},
			params:   Params{{Name: "min", Value: strconv.Itoa(minLen)}, {Name: "max", Value: strconv.Itoa(maxLen)}},
			keywords: []string{"minLength", "maxLength"},
			check: func() error {
				if minLen < 0 || minLen > maxLen {
					return fmt.Errorf("length needs 0 <= min <= max, got [%d, %d]", minLen, maxLen)
				}
				return nil
			},
		},
	}
}

// Range checks an ordered value against inclusive bounds. Bounds of a numeric
// type carry the minimum and maximum keywords; a range over any other ordered
// type, such as a string, is runtime-only because no JSON Schema keyword
// enforces it.
func Range[T cmp.Ordered](path FieldPath, low, high T) Constraint[T] {
	return Constraint[T]{
		path: path,
		rule: func(value T) error {
			if cmp.Compare(value, low) < 0 || cmp.Compare(value, high) > 0 {
				return fmt.Errorf("value is outside [%s, %s]", canonical(low), canonical(high))
			}
			return nil
		},
		spec: specification{
			name:     ruleRange,
			message:  MessageRange,
			groups:   []string{DefaultGroup},
			params:   Params{{Name: "min", Value: canonical(low)}, {Name: "max", Value: canonical(high)}},
			keywords: numericKeywords(low),
			check: func() error {
				if cmp.Compare(low, high) > 0 {
					return fmt.Errorf("range needs min <= max, got [%s, %s]", canonical(low), canonical(high))
				}
				return nil
			},
		},
	}
}

// Pattern compiles expr at construction and checks a string against it. The
// match is unanchored, which is the semantics of JSON Schema's pattern keyword.
// A malformed expression is rejected here, never at validation time, and the
// error wraps ErrInvalid.
func Pattern(path FieldPath, expr string) (Constraint[string], error) {
	compiled, err := regexp.Compile(expr)
	if err != nil {
		return Constraint[string]{}, fmt.Errorf("%w: pattern %q: %w", ErrInvalid, expr, err)
	}
	return Constraint[string]{
		path: path,
		rule: func(value string) error {
			if !compiled.MatchString(value) {
				return errors.New("value does not match the pattern")
			}
			return nil
		},
		spec: specification{
			name:     rulePattern,
			message:  MessagePattern,
			groups:   []string{DefaultGroup},
			params:   Params{{Name: "pattern", Value: expr}},
			keywords: []string{"pattern"},
		},
	}, nil
}

// Enum checks a comparable value against a closed set. An empty set is a
// malformed constraint, reported by Validate, not a rule that rejects
// everything.
func Enum[T comparable](path FieldPath, allowed ...T) Constraint[T] {
	values := slices.Clone(allowed)
	params := make(Params, 0, len(values))
	for _, value := range values {
		params = append(params, Param{Name: "value", Value: fmt.Sprint(value)})
	}
	return Constraint[T]{
		path: path,
		rule: func(value T) error {
			if !slices.Contains(values, value) {
				return fmt.Errorf("value %v is not in the allowed set", value)
			}
			return nil
		},
		spec: specification{
			name:     ruleEnum,
			message:  MessageEnum,
			groups:   []string{DefaultGroup},
			params:   params,
			keywords: []string{"enum"},
			check: func() error {
				if len(values) == 0 {
					return errors.New("enum needs at least one value")
				}
				return nil
			},
		},
	}
}

// canonical renders a rule parameter as canonical text. Numbers use Go's
// shortest round-trip decimal form, so metadata output is byte-stable and
// independent of locale and float formatting defaults.
func canonical[T cmp.Ordered](value T) string {
	switch typed := any(value).(type) {
	case float32:
		return strconv.FormatFloat(float64(typed), 'g', -1, 32)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

// numericKeywords reports the JSON Schema keywords that can enforce a range
// over the bound's type. Only numbers have them: minimum and maximum do not
// apply to a string.
func numericKeywords[T cmp.Ordered](sample T) []string {
	switch any(sample).(type) {
	case int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64:
		return []string{"minimum", "maximum"}
	default:
		return nil
	}
}
