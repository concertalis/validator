// Package conformance supplies reusable expectations for adapters that hand
// values to validator: http decodes a request body into a value and a presence,
// forms renders the same constraint metadata, and both need the presence, group
// and report semantics to stay the ones the ADR fixes.
//
// A check is described as data — the field or value a case supplies and the
// rules and paths it must fail with — so an adapter can run the same case set in
// its own test framework without importing a testing package from here. Detail
// text is not compared: it is prose for logs, while rule names, message keys and
// paths are the contract.
package conformance

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/concertalis/validator"
)

// Outcome is the comparable part of a validation run: the rule names that
// failed and the paths they name, both in report order. Detail and Message are
// left out so an expectation does not pin prose.
type Outcome struct {
	Rules []string
	Paths []validator.FieldPath
}

// Observe projects violations onto an Outcome, one rule and one path per
// violation, keeping report order.
func Observe(violations validator.Violations) Outcome {
	outcome := Outcome{
		Rules: make([]string, 0, len(violations)),
		Paths: make([]validator.FieldPath, 0, len(violations)),
	}
	for _, violation := range violations {
		outcome.Rules = append(outcome.Rules, violation.Rule)
		outcome.Paths = append(outcome.Paths, violation.Path)
	}
	return outcome
}

// Equal reports whether two outcomes name the same rules and paths in the same
// order.
func (o Outcome) Equal(other Outcome) bool {
	return slices.Equal(o.Rules, other.Rules) && slices.Equal(o.Paths, other.Paths)
}

// String renders the outcome as rule@path pairs, or "pass" when nothing failed.
func (o Outcome) String() string {
	if len(o.Rules) == 0 && len(o.Paths) == 0 {
		return "pass"
	}
	if len(o.Rules) != len(o.Paths) {
		return fmt.Sprintf("%d rules over %d paths", len(o.Rules), len(o.Paths))
	}
	pairs := make([]string, 0, len(o.Rules))
	for i, rule := range o.Rules {
		pairs = append(pairs, rule+"@"+o.Paths[i].String())
	}
	return strings.Join(pairs, ", ")
}

// Failures collects every mismatch a check found. It implements error, and an
// empty Failures is nil so a caller can test the result directly.
type Failures []string

// Error renders one mismatch per line.
func (f Failures) Error() string {
	if len(f) == 0 {
		return "conformance: no failures"
	}
	return "conformance: " + strings.Join(f, "; ")
}

// PresenceCase is one expectation for a single constraint: the field an adapter
// supplies and the outcome the constraint must report.
type PresenceCase[T any] struct {
	// Name identifies the case in a failure.
	Name string
	// Field is the value and presence the adapter supplied.
	Field validator.Field[T]
	// Want is the outcome the constraint must report.
	Want Outcome
}

// CheckPresence runs every case through constraint.Check and returns a Failures
// naming each mismatch, or nil when every case matches.
func CheckPresence[T any](constraint validator.Constraint[T], cases []PresenceCase[T]) error {
	var failures Failures
	for _, testCase := range cases {
		got := Observe(constraint.Check(testCase.Field))
		if !got.Equal(testCase.Want) {
			failures = append(failures, fmt.Sprintf(
				"%s: got %s, want %s", testCase.Name, got, testCase.Want))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return failures
}

// SchemaCase is one expectation for a whole schema: the value, the groups
// requested and the outcome the schema must report.
type SchemaCase[T any] struct {
	// Name identifies the case in a failure.
	Name string
	// Value is the whole value handed to the schema.
	Value T
	// Groups are the groups requested; none means the default group.
	Groups []string
	// Want is the outcome the schema must report.
	Want Outcome
}

// CheckSchema runs every case through schema.Validate and returns a Failures
// naming each mismatch, or nil when every case matches.
func CheckSchema[T any](schema *validator.Schema[T], cases []SchemaCase[T]) error {
	var failures Failures
	for _, testCase := range cases {
		got := Observe(schema.Validate(testCase.Value, testCase.Groups...).Violations)
		if !got.Equal(testCase.Want) {
			failures = append(failures, fmt.Sprintf(
				"%s: got %s, want %s", testCase.Name, got, testCase.Want))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return failures
}

// ErrFailures is returned wrapped by a Failures with at least one mismatch, so
// a caller can test errors.Is(err, conformance.ErrFailures) without matching
// text.
var ErrFailures = errors.New("conformance: expectation failed")

// Unwrap exposes ErrFailures, keeping errors.Is useful while Error keeps the
// individual mismatches.
func (f Failures) Unwrap() error {
	if len(f) == 0 {
		return nil
	}
	return ErrFailures
}
