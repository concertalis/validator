package validator

import (
	"fmt"
	"slices"
)

// --- Cross-field rules ---------------------------------------------------

// crossSpecification is the non-generic half of a cross-field rule: the facts a
// report or a schema generator reads.
type crossSpecification struct {
	name    string
	message MessageKey
	groups  []string
}

// CrossField is a rule over a whole value, for the decisions no single field can
// make: one date before another, a password matching its confirmation, a total
// equal to its parts.
//
// A cross-field rule is a value like a Constraint, built by NewCross and never
// assembled from exported fields. Its metadata is always runtime-only, because
// no JSON Schema keyword can enforce a Go function.
type CrossField[T any] struct {
	rule  func(value T) error
	paths []FieldPath
	spec  crossSpecification
}

// NewCross builds a cross-field rule. The rule receives the whole value and
// returns an error describing the failure, or nil.
//
// Use Over to name the paths the rule decides between. A rule without a path is
// malformed: a failure has to say where to look.
func NewCross[T any](name string, rule func(value T) error) CrossField[T] {
	return CrossField[T]{
		rule: rule,
		spec: crossSpecification{
			name:    name,
			message: MessageCrossField,
			groups:  []string{DefaultGroup},
		},
	}
}

// Over replaces the paths the rule declares. The first path is the violation's
// Path and the rest are its Related paths, so a failure names every declared
// path. Over() with no paths clears them, which Validate reports as malformed.
func (c CrossField[T]) Over(paths ...FieldPath) CrossField[T] {
	c.paths = slices.Clone(paths)
	return c
}

// Paths returns the paths this rule declares.
func (c CrossField[T]) Paths() []FieldPath {
	return slices.Clone(c.paths)
}

// Groups returns the groups this rule belongs to.
func (c CrossField[T]) Groups() []string {
	return slices.Clone(c.spec.groups)
}

// In replaces the rule's groups. With no groups named it belongs to
// DefaultGroup again, so In() is not a way to remove a rule from a run.
func (c CrossField[T]) In(groups ...string) CrossField[T] {
	c.spec.groups = normalizeGroups(groups)
	return c
}

// WithMessage replaces the message key a violation carries.
func (c CrossField[T]) WithMessage(key MessageKey) CrossField[T] {
	c.spec.message = key
	return c
}

// Run applies the rule to the whole value and returns at most one violation.
// The violation's Path is the first declared path and its Related paths are the
// rest, so every declared path is named.
//
// Group selection is the schema's business: a Check is run only when one of its
// groups was requested. Run itself always applies the rule.
func (c CrossField[T]) Run(value T) Violations {
	if c.rule == nil {
		return Violations{c.failure("cross-field rule has no function")}
	}
	if err := c.rule(value); err != nil {
		return Violations{c.failure(err.Error())}
	}
	return nil
}

// failure builds the violation a failed run reports.
func (c CrossField[T]) failure(detail string) Violation {
	violation := Violation{
		Path:    c.primaryPath(),
		Rule:    c.spec.name,
		Message: c.spec.message,
		Detail:  detail,
	}
	if len(c.paths) > 1 {
		violation.Related = slices.Clone(c.paths[1:])
	}
	return violation
}

// primaryPath is the path a violation names first. A malformed rule with no path
// reports the root rather than panicking.
func (c CrossField[T]) primaryPath() FieldPath {
	if len(c.paths) == 0 {
		return RootPath()
	}
	return c.paths[0]
}

// Validate reports a malformed cross-field rule. Every failure wraps ErrInvalid,
// so a caller tests the kind of failure without matching strings.
func (c CrossField[T]) Validate() error {
	if c.rule == nil {
		return fmt.Errorf("%w: %s has no rule", ErrInvalid, c.describe())
	}
	if c.spec.name == "" {
		return fmt.Errorf("%w: cross-field rule has no name", ErrInvalid)
	}
	if c.spec.message == "" {
		return fmt.Errorf("%w: %s has no message key", ErrInvalid, c.describe())
	}
	if len(c.paths) == 0 {
		return fmt.Errorf("%w: %s names no path", ErrInvalid, c.describe())
	}
	for _, path := range c.paths {
		if err := path.Validate(); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalid, c.describe(), err)
		}
	}
	if err := validateGroups(c.spec.groups); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalid, c.describe(), err)
	}
	return nil
}

// describe names the rule in an error message.
func (c CrossField[T]) describe() string {
	if c.spec.name == "" {
		return "unnamed cross-field rule"
	}
	return fmt.Sprintf("cross-field rule %q", c.spec.name)
}

// Metadata describes the rule. Paths, groups and message come from the rule; a
// cross-field rule carries no parameters and no JSON Schema keyword, so
// RuntimeOnly reports true.
func (c CrossField[T]) Metadata() Metadata {
	return Metadata{
		Paths:   c.Paths(),
		Rule:    c.spec.name,
		Message: c.spec.message,
		Groups:  c.Groups(),
	}
}

// groupSelected reports whether a check that belongs to have runs under the
// groups a caller requested. Requesting no group means DefaultGroup, matching
// Validate(value) with no groups named; a check that belongs to a named group
// does not run under the default.
func groupSelected(have, requested []string) bool {
	if len(requested) == 0 {
		return slices.Contains(have, DefaultGroup)
	}
	for _, group := range requested {
		if slices.Contains(have, group) {
			return true
		}
	}
	return false
}
