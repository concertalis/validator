package validator

import "fmt"

// --- Checks --------------------------------------------------------------

// Check is one thing a schema can run against a whole value: a constraint bound
// to a field accessor, or a cross-field rule over the value itself.
type Check[T any] interface {
	Paths() []FieldPath
	Groups() []string
	Validate() error
	Run(value T) Violations
	Metadata() Metadata
}

// boundConstraint is a Constraint bound to the accessor that supplies its
// field. Bind infers both type parameters, so the accessor and the constraint
// cannot disagree about the field type.
type boundConstraint[S, F any] struct {
	read       func(S) Field[F]
	constraint Constraint[F]
}

// Bind ties a constraint to an accessor over the value being validated.
//
// The accessor is a function, so the compiler checks that a constraint over
// string is not bound to a field of type int, and no reflection or struct tag
// is involved.
func Bind[S, F any](c Constraint[F], read func(S) Field[F]) Check[S] {
	return boundConstraint[S, F]{constraint: c, read: read}
}

// Paths returns the field the bound constraint applies to.
func (b boundConstraint[S, F]) Paths() []FieldPath {
	return b.constraint.Paths()
}

// Groups returns the groups the bound constraint belongs to.
func (b boundConstraint[S, F]) Groups() []string {
	return b.constraint.Groups()
}

// Validate reports a malformed constraint or a missing accessor.
func (b boundConstraint[S, F]) Validate() error {
	if b.read == nil {
		return fmt.Errorf("%w: %s has no accessor", ErrInvalid, b.constraint.describe())
	}
	return b.constraint.Validate()
}

// Run reads the field from the whole value and checks it. A missing accessor is
// a violation rather than a panic, matching Constraint.Check on a nil rule.
func (b boundConstraint[S, F]) Run(value S) Violations {
	if b.read == nil {
		metadata := b.constraint.Metadata()
		rule := metadata.Rule
		if rule == "" {
			rule = "bind"
		}
		message := metadata.Message
		if message == "" {
			message = MessageCustom
		}
		return Violations{{
			Path:    b.primaryPath(),
			Rule:    rule,
			Message: message,
			Detail:  "bound check has no accessor",
		}}
	}
	return b.constraint.Check(b.read(value))
}

// primaryPath is the field a missing accessor reports, or the root when the
// constraint carries no path.
func (b boundConstraint[S, F]) primaryPath() FieldPath {
	if paths := b.constraint.Paths(); len(paths) > 0 {
		return paths[0]
	}
	return RootPath()
}

// Metadata describes the bound constraint. Binding adds no metadata of its own:
// the accessor is how the field is reached, not part of the contract.
func (b boundConstraint[S, F]) Metadata() Metadata {
	return b.constraint.Metadata()
}

// --- Schema --------------------------------------------------------------

// Schema is an ordered set of checks over one value.
//
// A schema is built by NewSchema and configured with Add. Once construction
// finishes it is immutable: Add is a configuration step, and Validate only reads
// the stored checks, so it is safe to call from many goroutines at once.
type Schema[T any] struct {
	name   string
	checks []Check[T]
}

// NewSchema starts an empty schema. Checks are added with Add.
func NewSchema[T any](name string) *Schema[T] {
	return &Schema[T]{name: name}
}

// Name returns the schema's name.
func (s *Schema[T]) Name() string {
	return s.name
}

// Add validates every check and stores them in the order given. It stores none
// of them when one is malformed, so a schema that exists is a schema that can
// run.
func (s *Schema[T]) Add(checks ...Check[T]) error {
	for i, check := range checks {
		if check == nil {
			return fmt.Errorf("%w: check %d is nil", ErrInvalid, i)
		}
		if err := check.Validate(); err != nil {
			return fmt.Errorf("add check %d: %w", i, err)
		}
	}
	s.checks = append(s.checks, checks...)
	return nil
}

// Validate runs the checks selected by groups and returns their violations in
// insertion order, then in each check's own order.
//
// With no groups named it runs the checks that belong to DefaultGroup;
// otherwise it runs exactly the checks that name one of the requested groups.
func (s *Schema[T]) Validate(value T, groups ...string) Report {
	var violations Violations
	for _, check := range s.checks {
		if !groupSelected(check.Groups(), groups) {
			continue
		}
		violations = append(violations, check.Run(value)...)
	}
	return Report{Violations: violations}
}

// Metadata returns one entry per stored check, in insertion order. No map is
// involved, so the result is identical across runs.
func (s *Schema[T]) Metadata() []Metadata {
	entries := make([]Metadata, 0, len(s.checks))
	for _, check := range s.checks {
		entries = append(entries, check.Metadata())
	}
	return entries
}
