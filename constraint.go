package validator

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ErrInvalid is wrapped by every malformed constraint, path or presence.
var ErrInvalid = errors.New("validator: invalid constraint")

// DefaultGroup is the group a constraint belongs to when it names none.
const DefaultGroup = "default"

// rulePresence reports a field whose presence the caller did not state.
const rulePresence = "presence"

// --- Presence ------------------------------------------------------------

// Presence says what the caller knew about a field before validation.
//
// A present zero value and an absent field are different facts: "" supplied by
// a caller is a value, while "" invented because a field was missing is not.
type Presence uint8

const (
	// PresenceUnspecified means the caller did not say what was known. It is the
	// zero value on purpose: a Field built without a presence is rejected loudly
	// instead of being read as absent.
	PresenceUnspecified Presence = iota

	// PresenceAbsent means the input did not contain the field.
	PresenceAbsent

	// PresenceNull means the input contained an explicit null.
	PresenceNull

	// PresencePresent means the input contained a value, including the zero
	// value of its type.
	PresencePresent
)

// String renders the presence as a lower-case name.
func (p Presence) String() string {
	switch p {
	case PresenceUnspecified:
		return "unspecified"
	case PresenceAbsent:
		return "absent"
	case PresenceNull:
		return "null"
	case PresencePresent:
		return "present"
	default:
		return "unknown(" + strconv.Itoa(int(p)) + ")"
	}
}

// Validate reports a presence outside the defined states. The zero value is
// invalid: a caller that never said what it knew has not supplied an answer.
func (p Presence) Validate() error {
	switch p {
	case PresenceAbsent, PresenceNull, PresencePresent:
		return nil
	default:
		return fmt.Errorf("%w: unknown presence %d", ErrInvalid, p)
	}
}

// --- Field paths ---------------------------------------------------------

// FieldPath names the part of a value a constraint applies to. The empty path
// is the root and prints as ".".
type FieldPath string

// RootPath is the path of the value itself.
func RootPath() FieldPath {
	return ""
}

// ParsePath reads the dotted form and rejects a malformed path.
func ParsePath(s string) (FieldPath, error) {
	path := FieldPath(s)
	if err := path.Validate(); err != nil {
		return "", err
	}
	return path, nil
}

// String renders the canonical path, with "." for the root.
func (p FieldPath) String() string {
	if p.IsRoot() {
		return "."
	}
	return string(p)
}

// IsRoot reports the empty path.
func (p FieldPath) IsRoot() bool {
	return p == ""
}

// Child appends a field name. It does not validate what it appends; Add and
// Validate do.
func (p FieldPath) Child(name string) FieldPath {
	if p.IsRoot() {
		return FieldPath(name)
	}
	return p + "." + FieldPath(name)
}

// Index appends an element index. It does not validate the index; Add and
// Validate do.
func (p FieldPath) Index(i int) FieldPath {
	return FieldPath(string(p) + "[" + strconv.Itoa(i) + "]")
}

// Parent returns the containing path and false at the root. A trailing index is
// stripped before a trailing field name, so the parent of items[0] is items and
// the parent of items[0].sku is items[0].
func (p FieldPath) Parent() (FieldPath, bool) {
	if p.IsRoot() {
		return "", false
	}
	text := string(p)
	if strings.HasSuffix(text, "]") {
		if before, _, found := strings.CutLast(text, "["); found {
			return FieldPath(before), true
		}
	}
	if before, _, found := strings.CutLast(text, "."); found {
		return FieldPath(before), true
	}
	return RootPath(), true
}

// Validate checks every segment against the path grammar: dotted field names
// matching [A-Za-z_][A-Za-z0-9_]* with optional bracketed non-negative indices.
func (p FieldPath) Validate() error {
	if p.IsRoot() {
		return nil
	}
	for segment := range strings.SplitSeq(string(p), ".") {
		if err := validateSegment(segment); err != nil {
			return fmt.Errorf("%w: path %q: %w", ErrInvalid, string(p), err)
		}
	}
	return nil
}

// validateSegment checks one field name with its optional bracketed indices.
// A field name may be indexed more than once, as in matrix[0][1].
func validateSegment(segment string) error {
	name, rest, indexed := strings.Cut(segment, "[")
	if !validName(name) {
		return fmt.Errorf("field name %q is not [A-Za-z_][A-Za-z0-9_]*", name)
	}
	if !indexed {
		return nil
	}
	for {
		index, after, closed := strings.Cut(rest, "]")
		if !closed {
			return errors.New("missing closing bracket")
		}
		if _, err := strconv.ParseUint(index, 10, 32); err != nil {
			return fmt.Errorf("index %q is not a non-negative integer", index)
		}
		if after == "" {
			return nil
		}
		next, ok := strings.CutPrefix(after, "[")
		if !ok {
			return fmt.Errorf("unexpected %q after an index", after)
		}
		rest = next
	}
}

// validName reports whether s matches [A-Za-z_][A-Za-z0-9_]*.
func validName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// --- Fields and rules ----------------------------------------------------

// Field carries one value and what the caller knew about its presence.
type Field[T any] struct {
	Value    T
	Presence Presence
}

// Present reports a supplied value, including the zero value of T.
func Present[T any](value T) Field[T] {
	return Field[T]{Presence: PresencePresent, Value: value}
}

// Absent reports a field the input did not contain.
func Absent[T any]() Field[T] {
	return Field[T]{Presence: PresenceAbsent}
}

// Null reports an explicit null.
func Null[T any]() Field[T] {
	return Field[T]{Presence: PresenceNull}
}

// IsAbsent reports PresenceAbsent. A null field is not absent.
func (f Field[T]) IsAbsent() bool {
	return f.Presence == PresenceAbsent
}

// Rule checks one value and returns an error describing the failure, or nil.
//
// A rule is a pure function value: it is never handed a database, a network, a
// clock or a context, so it cannot perform I/O of its own.
type Rule[T any] func(value T) error

// --- Constraints ---------------------------------------------------------

// specification is the non-generic half of a constraint: the facts a report or
// a schema generator reads, and the rule-specific parameter check.
type specification struct {
	check    func() error
	name     string
	message  MessageKey
	groups   []string
	params   Params
	keywords []string
	required bool
}

// Constraint is one rule over one field, with the metadata a generator reads.
//
// A constraint is built by a constructor and never assembled from exported
// fields, so one with a nil rule or an empty name cannot be constructed by
// accident. It is a value: copying it copies the immutable description, never a
// reference to mutable state.
type Constraint[T any] struct {
	rule Rule[T]
	path FieldPath
	spec specification
}

// New builds a custom constraint. A custom rule is always runtime-only: a
// generator cannot read the Go function it was given.
func New[T any](path FieldPath, name string, rule Rule[T]) Constraint[T] {
	return Constraint[T]{
		path: path,
		rule: rule,
		spec: specification{
			name:    name,
			message: MessageCustom,
			groups:  []string{DefaultGroup},
		},
	}
}

// Paths returns the field this constraint applies to.
func (c Constraint[T]) Paths() []FieldPath {
	return []FieldPath{c.path}
}

// Groups returns the groups this constraint belongs to.
func (c Constraint[T]) Groups() []string {
	return slices.Clone(c.spec.groups)
}

// In replaces the constraint's groups. With no groups named it belongs to
// DefaultGroup again, so In() is not a way to remove a constraint from a run.
func (c Constraint[T]) In(groups ...string) Constraint[T] {
	c.spec.groups = normalizeGroups(groups)
	return c
}

// WithMessage replaces the message key a violation carries.
func (c Constraint[T]) WithMessage(key MessageKey) Constraint[T] {
	c.spec.message = key
	return c
}

// Check runs the constraint against one field and returns at most one
// violation. It is a pure switch over presence:
//
//   - an unspecified presence yields one presence violation;
//   - an absent or null field yields one violation only when the constraint is
//     required;
//   - a present value runs the rule.
func (c Constraint[T]) Check(field Field[T]) Violations {
	if err := field.Presence.Validate(); err != nil {
		return Violations{{
			Path:    c.path,
			Rule:    rulePresence,
			Message: MessagePresence,
			Detail:  err.Error(),
		}}
	}
	switch field.Presence {
	case PresenceAbsent, PresenceNull:
		if !c.spec.required {
			return nil
		}
		return Violations{{
			Path:    c.path,
			Rule:    c.spec.name,
			Message: c.spec.message,
			Detail:  "field is " + field.Presence.String(),
		}}
	case PresencePresent:
		if c.rule == nil {
			return Violations{{
				Path:    c.path,
				Rule:    c.spec.name,
				Message: c.spec.message,
				Detail:  "constraint has no rule",
			}}
		}
		if err := c.rule(field.Value); err != nil {
			return Violations{{
				Path:    c.path,
				Rule:    c.spec.name,
				Message: c.spec.message,
				Detail:  err.Error(),
			}}
		}
	}
	return nil
}

// Validate reports a malformed constraint. Every failure wraps ErrInvalid, so a
// caller tests the kind of failure without matching strings.
func (c Constraint[T]) Validate() error {
	if c.rule == nil {
		return fmt.Errorf("%w: %s has no rule", ErrInvalid, c.describe())
	}
	if err := c.path.Validate(); err != nil {
		return err
	}
	if c.spec.name == "" {
		return fmt.Errorf("%w: constraint has no rule name", ErrInvalid)
	}
	if c.spec.message == "" {
		return fmt.Errorf("%w: %s has no message key", ErrInvalid, c.describe())
	}
	if err := validateGroups(c.spec.groups); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrInvalid, c.describe(), err)
	}
	if c.spec.check != nil {
		if err := c.spec.check(); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalid, c.describe(), err)
		}
	}
	return nil
}

// describe names the constraint in an error message.
func (c Constraint[T]) describe() string {
	if c.spec.name == "" {
		return "unnamed constraint"
	}
	return fmt.Sprintf("constraint %q", c.spec.name)
}

// --- Violations ----------------------------------------------------------

// Violation is one failed constraint.
type Violation struct {
	Path    FieldPath
	Rule    string
	Message MessageKey
	Detail  string
	Related []FieldPath
}

// Error renders one line: path, rule and message key. It never renders the
// value, because a value may be a secret.
func (v Violation) Error() string {
	return v.Path.String() + ": " + v.Rule + " (" + string(v.Message) + ")"
}

// Violations is a failed validation. It implements error.
type Violations []Violation

// Error renders the first violation and the number of others.
func (vs Violations) Error() string {
	if len(vs) == 0 {
		return "validator: no violations"
	}
	if len(vs) == 1 {
		return vs[0].Error()
	}
	return vs[0].Error() + " (and " + strconv.Itoa(len(vs)-1) + " more)"
}

// --- Helpers -------------------------------------------------------------

// normalizeGroups returns the given groups, or the default group when none was
// named. A constraint never belongs to no group.
func normalizeGroups(groups []string) []string {
	if len(groups) == 0 {
		return []string{DefaultGroup}
	}
	return slices.Clone(groups)
}

// validateGroups rejects an empty group list, an empty name or a duplicate.
func validateGroups(groups []string) error {
	if len(groups) == 0 {
		return errors.New("no groups")
	}
	seen := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		if group == "" {
			return errors.New("empty group name")
		}
		if _, ok := seen[group]; ok {
			return fmt.Errorf("duplicate group %q", group)
		}
		seen[group] = struct{}{}
	}
	return nil
}
