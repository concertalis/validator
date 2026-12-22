# ADR 0001: The validator public contract

- **Status:** Accepted
- **Date:** 2026-12-02
- **Deciders:** Phillarmonic Software
- **Scope:** the v0.1.0 public API of `github.com/concertalis/validator`
- **Sources:** ecosystem specification §4 (Validator), §2 (component table), §12.1 (graph contract); contracts ADR 0001; governance ADR 0002 (package names)

## Context

The specification gives `validator` one paragraph in §4:

> Validator: reusable typed constraints, field paths, cross-field rules, groups
> and custom registered functions. Distinguish missing from explicit zero and
> invalid input. Validation must not query databases implicitly; business
> constraints live in application services. Publish machine-readable constraints
> and localized user messages. Schema generation must distinguish enforceable
> JSON Schema constraints from custom runtime-only rules.

The component table in §2 adds the budget: `validator` may depend on `contracts`
and on nothing else in the ecosystem. `http` and `forms` consume it, the
intelligence engine reads the `validator` node kind, and the whole component
lands at M2.

Six requirements are packed into that paragraph, and each one rules out a design
that would otherwise be convenient:

- **Typed constraints and field paths** rule out rules that exist only as a
  closure attached to a struct tag: a path has to be a value a report can name
  and a renderer can look up.
- **Cross-field rules** rule out a field-at-a-time interface as the only shape.
- **Groups** rule out "validate everything" as the only entry point.
- **Missing versus zero versus invalid** rule out treating the Go zero value as
  "not supplied", which is the single most common bug in validators: an empty
  string and an absent string are different facts, and a bool `false` is a fact,
  not an absence.
- **No implicit I/O** rules out a rule that reaches for a database through a
  global or a context value.
- **Machine-readable metadata and localized messages** rule out publishing a
  predicate without publishing why it failed, and rule out baking English prose
  into a constraint.

Two failure modes are worth naming because the alternative design is tempting:

- **The magic validator.** Reflection over struct tags, a global registry of
  rules, a rule that silently treats "missing" as zero, and a panic when a
  pattern does not compile. It reads beautifully in a README and is impossible to
  check: no type error, no static analysis, no honest schema.
- **The unreadable constraint.** A constraint that is only a function. It
  validates, but the OpenAPI generator, the form renderer and the intelligence
  graph have to guess what it means, and the localized message is a string
  formatted at the call site.

This ADR fixes the v0.1.0 surface, the semantics the signatures cannot carry, and
what this milestone deliberately does not do.

## Decision

### 1. Two packages, one dependency direction

The module publishes a root package, `validator`, and one subpackage,
`descriptor`. The root package imports only the standard library in v0.1.0. The
`descriptor` package imports `contracts` for the identifier and schema-version
values a graph node has to carry.

The package name is `validator`, which is not a standard-library package name.
Checked against the installed toolchain:

```console
$ go version
go version go1.27.4 darwin/arm64
$ go list std | grep -Ex 'validator'
$ echo $?
1
```

The grep matches nothing, so importing `github.com/concertalis/validator` never
shadows a standard-library name at a call site. Governance ADR 0002 sets the
rule; this package passes it without an exception.

### 2. Constraints are values; accessors are functions

A `Constraint` is a value: a field path, a rule, a message key, a group list
and the metadata a schema generator reads. It is built by a constructor, never
assembled from exported fields, so a constraint with a nil rule or an empty name
cannot be constructed by accident.

The value a rule checks is delivered by an accessor function the caller writes:

```go
validator.Bind(
    validator.Length[string]("name", 3, 64),
    func(u CreateUser) validator.Field[string] { return validator.Present(u.Name) },
)
```

`Bind` infers both type parameters, so the accessor is checked at compile time:
a constraint over `string` cannot be bound to a field of type `int`. There is no
reflection, no struct tag, and no global rule registry anywhere in the package.
The cost is one small accessor per validated field. Generated code can emit those
accessors later without changing this contract, which is exactly why the contract
should not start with reflection.

A rule is a pure function value. It receives a value and returns an error
describing the failure, or nil. It cannot reach a database, a network, a clock or
a context, because it is never handed one. Callers that need such a comparison
compute it before validation and pass the result in, which is what "business
constraints live in application services" means in practice.

Custom rules are values, not registrations. `New` names one and marks it
runtime-only; there is no global table to look a name up in, because a global
table is a service locator. A registry that a caller builds and passes explicitly
is the caller's own type.

### 3. Missing, null and zero are three facts

`Presence` is carried beside the value, and it has four states:

| State | Meaning | `Required` | Other rules |
|---|---|---|---|
| `PresenceUnspecified` | the caller did not say | violation | not run |
| `PresenceAbsent` | the input did not contain the field | violation | skipped |
| `PresenceNull` | the input contained an explicit null | violation | skipped |
| `PresencePresent` | the input contained a value, including the zero value | passes | run |

`Field.IsAbsent` is true only for `PresenceAbsent`; a null field is not
absent, and a caller that wants "no value" tests both. `PresenceUnspecified` is
the zero value on purpose: a `Field` built without
saying what was known is rejected loudly instead of being silently read as
absent, which is the failure this component exists to prevent. A present zero —
`""`, `0`, `false` — is a value, so `Range[int]("age", 18, 120)` rejects `0` while
an absent age passes unless the constraint is required. Invalid input is a third
thing again: with a typed accessor a type error is a compile error, so at runtime
"invalid" means a malformed constraint, reported by `Validate`, never a panic.

### 4. Rule name, message key and schema keywords are the contract

Every constraint publishes a `Metadata` value: its paths, rule name, message key,
canonical parameters, groups and the JSON Schema keywords that can enforce it.
The built-in rules are fixed:

| Rule | Parameters | JSON Schema keywords | Message key |
|---|---|---|---|
| `required` | none | `required` | `validator.required` |
| `length` | `min`, `max` | `minLength`, `maxLength` | `validator.length` |
| `range` | `min`, `max` | `minimum`, `maximum` | `validator.range` |
| `pattern` | `pattern` | `pattern` | `validator.pattern` |
| `enum` | `value` (repeated) | `enum` | `validator.enum` |

A constraint built with `New` carries no keywords, so `Metadata.RuntimeOnly`
reports true. That is the §4 requirement made checkable: a generator can tell an
enforceable rule from one only this package can run, because an unexpressible rule
does not invent a keyword. Parameters are stored as canonical text — the shortest
decimal form for numbers — so metadata output is byte-stable and independent of
locale, map order and float formatting.

Two details of that table are fixed here because a generator reads them:

- `length` counts Unicode code points, the unit `minLength` and `maxLength` are
  defined in, not bytes. Two two-byte characters have length two.
- `range` carries `minimum` and `maximum` only when its bounds are numeric.
  `Range` accepts any `cmp.Ordered` type, and a range over a string is a valid
  runtime rule that no JSON Schema keyword can enforce, so its metadata carries no
  keywords and `RuntimeOnly` reports true.

The message is a key, not prose. `translation`, the HTTP layer or the form layer
resolves it. This package ships the key and the canonical parameters, and never
formats a sentence a user reads.

### 5. Groups

A constraint belongs to one or more groups. With no group named, it belongs to
`DefaultGroup`, and `Validate(value)` runs that group. `Validate(value, "create")`
runs exactly the constraints that name `create`; an ungrouped constraint does not
run under a non-default group. Naming any group therefore excludes the default
group, which has to be named explicitly: `Validate(value, DefaultGroup, "create")`
runs both. Group selection is deterministic: constraints are checked in the order
they were added, and a report keeps that order.

### 6. API sketch for v0.1.0

Every exported identifier of the root package in v0.1.0 appears below. The sketch
is the specification for the compile probe in `internal/probe`, which copies the
signatures without a package dependency.

```go
package validator

import (
	"cmp"
	"errors"
)

// ErrInvalid is wrapped by every malformed constraint, path or preset.
var ErrInvalid = errors.New("validator: invalid constraint")

// --- Presence ------------------------------------------------------------

type Presence uint8

const (
	PresenceUnspecified Presence = iota
	PresenceAbsent
	PresenceNull
	PresencePresent
)

func (p Presence) String() string
func (p Presence) Validate() error

// --- Field paths ---------------------------------------------------------

type FieldPath string

func RootPath() FieldPath
func ParsePath(s string) (FieldPath, error)

func (p FieldPath) String() string
func (p FieldPath) IsRoot() bool
func (p FieldPath) Child(name string) FieldPath
func (p FieldPath) Index(i int) FieldPath
func (p FieldPath) Parent() (FieldPath, bool)
func (p FieldPath) Validate() error

// --- Fields and rules ----------------------------------------------------

type Field[T any] struct {
	Value    T
	Presence Presence
}

func Present[T any](value T) Field[T]
func Absent[T any]() Field[T]
func Null[T any]() Field[T]

func (f Field[T]) IsAbsent() bool

type Rule[T any] func(value T) error

// --- Messages and metadata ----------------------------------------------

type MessageKey string

const (
	MessageRequired   MessageKey = "validator.required"
	MessageLength     MessageKey = "validator.length"
	MessageRange      MessageKey = "validator.range"
	MessagePattern    MessageKey = "validator.pattern"
	MessageEnum       MessageKey = "validator.enum"
	MessageCustom     MessageKey = "validator.custom"
	MessageCrossField MessageKey = "validator.cross_field"
	MessagePresence   MessageKey = "validator.presence"
)

type Param struct {
	Name  string
	Value string
}

type Params []Param

func (p Params) Get(name string) (Param, bool)

type Metadata struct {
	Paths          []FieldPath
	Rule           string
	Message        MessageKey
	Params         Params
	Groups         []string
	SchemaKeywords []string
}

func (m Metadata) RuntimeOnly() bool
func (m Metadata) Validate() error

// --- Constraints ---------------------------------------------------------

const DefaultGroup = "default"

type Constraint[T any] struct{ /* unexported fields */ }

func New[T any](path FieldPath, name string, rule Rule[T]) Constraint[T]
func Required[T any](path FieldPath) Constraint[T]
func Length[T ~string](path FieldPath, min, max int) Constraint[T]
func Range[T cmp.Ordered](path FieldPath, min, max T) Constraint[T]
func Pattern(path FieldPath, expr string) (Constraint[string], error)
func Enum[T comparable](path FieldPath, allowed ...T) Constraint[T]

func (c Constraint[T]) Paths() []FieldPath
func (c Constraint[T]) Groups() []string
func (c Constraint[T]) In(groups ...string) Constraint[T]
func (c Constraint[T]) WithMessage(key MessageKey) Constraint[T]
func (c Constraint[T]) Check(field Field[T]) Violations
func (c Constraint[T]) Validate() error
func (c Constraint[T]) Metadata() Metadata

// --- Cross-field rules ---------------------------------------------------

type CrossField[T any] struct{ /* unexported fields */ }

func NewCross[T any](name string, rule func(value T) error) CrossField[T]

func (c CrossField[T]) Over(paths ...FieldPath) CrossField[T]
func (c CrossField[T]) In(groups ...string) CrossField[T]
func (c CrossField[T]) WithMessage(key MessageKey) CrossField[T]
func (c CrossField[T]) Paths() []FieldPath
func (c CrossField[T]) Groups() []string
func (c CrossField[T]) Validate() error
func (c CrossField[T]) Run(value T) Violations
func (c CrossField[T]) Metadata() Metadata

// --- Schema and binding --------------------------------------------------

type Check[T any] interface {
	Paths() []FieldPath
	Groups() []string
	Validate() error
	Run(value T) Violations
	Metadata() Metadata
}

func Bind[S, F any](c Constraint[F], read func(S) Field[F]) Check[S]

type Schema[T any] struct{ /* unexported fields */ }

func NewSchema[T any](name string) *Schema[T]

func (s *Schema[T]) Name() string
func (s *Schema[T]) Add(checks ...Check[T]) error
func (s *Schema[T]) Validate(value T, groups ...string) Report
func (s *Schema[T]) Metadata() []Metadata

// --- Violations and reports ---------------------------------------------

type Violation struct {
	Path    FieldPath
	Rule    string
	Message MessageKey
	Detail  string
	Related []FieldPath
}

func (v Violation) Error() string

type Violations []Violation

func (vs Violations) Error() string

type Report struct {
	Violations Violations
}

func (r Report) OK() bool
func (r Report) Err() error
func (r Report) ByPath(path FieldPath) Violations
func (r Report) Paths() []FieldPath
```

The `descriptor` package, landed by the descriptor task before the release, is
sketched here so its dependency on `contracts` is ratified with the rest of
v0.1.0:

```go
package descriptor

import (
	"github.com/concertalis/contracts"

	"github.com/concertalis/validator"
)

const (
	// NodeKindValidator is the graph node kind from specification §12.1.
	NodeKindValidator = "validator"
)

type Evidence string

const (
	EvidenceVerifiedStatic Evidence = "verified static"
	EvidenceDeclared       Evidence = "declared"
	EvidenceInferred       Evidence = "inferred"
)

func (e Evidence) Validate() error

type Param struct {
	Name  string
	Value string
}

// Constraint is the wire form of one validator.Metadata entry.
type Constraint struct {
	Paths          []string
	Rule           string
	Message        string
	Params         []Param
	Groups         []string
	SchemaKeywords []string
	RuntimeOnly    bool
}

func ConstraintFrom(metadata validator.Metadata) Constraint
func ConstraintsFrom(metadata []validator.Metadata) []Constraint

type Descriptor struct {
	SchemaVersion contracts.SchemaVersion
	ID            string
	Kind          string
	Source        contracts.SourceSpan
	Evidence      Evidence
	Constraints   []Constraint
}

func New(name string, source contracts.SourceSpan, evidence Evidence, metadata []validator.Metadata) Descriptor
func CurrentSchemaVersion() contracts.SchemaVersion

func (d Descriptor) Validate() error
func (d Descriptor) JSON() ([]byte, error)
```

The record reuses `contracts.SourceSpan` rather than declaring its own span type, so a reader
parses one span shape across the ecosystem. `ID` is a kind-prefixed string
(`validator:create-user`), not a `contracts.QualifiedID`; container ADR 0003 §4 fixes that
grammar and the revision history below records why the qualified identifier was dropped.
`Constraint` is declared here because the descriptor JSON keys are
snake_case and are pinned by a golden file under `descriptor/testdata`; `validator.Metadata`
keeps its Go spelling and is not itself a wire format. `Descriptor.JSON` renders indented
JSON with a trailing newline, and `Descriptor.Validate` requires the descriptor kind, a
non-zero schema version, a valid qualified ID, a named source file, one of the three static
evidence categories and well-formed constraints.

### 7. Semantics the sketch does not carry

**Field paths.** A path is a dotted sequence of field names with bracketed
indices, `user.addresses[0].city`. A field name matches
`[A-Za-z_][A-Za-z0-9_]*`; an index is a non-negative decimal integer, and a field
name may carry more than one index, as in `matrix[0][1]`. The empty
path is the root and prints as `"."` at the top of a report. `Child` and `Index`
are total and do not validate what they append; `Validate` and `ParsePath` do, and
`ParsePath` wraps `ErrInvalid`. `Parent` strips a trailing index before a
trailing field name, so the parent of `items[0]` is `items` and the parent of
`items[0].sku` is `items[0]`; it reports false at the root.

**Constraint checking.** `Constraint.Check` is a pure switch over presence: an
unspecified presence yields one violation with rule `presence` and message
`validator.presence`; absent or null yields one violation only when the constraint
is required; present runs the rule and yields one violation carrying the rule's
error text as `Detail`. A constraint contributes at most one violation per value,
because a rule answers a yes/no question and the metadata explains it.

**Cross-field rules.** `CrossField` runs a function over the whole value, for
rules no single field can decide — one date before another, a password matching
its confirmation, a total equal to its parts. `Over` records the paths involved so
metadata and reports name them, and it replaces the whole list: a second `Over`
call discards the paths the first named, and `Over()` with no paths clears them,
which `CrossField.Validate` reports as malformed. The first path is the
violation's `Path`, the rest are `Related`. A cross-field rule is always
runtime-only, because a generator cannot read the Go function it was given.

**Report indexing.** `Report.Paths` and `Report.ByPath` index `Violation.Path`
only. `Related` paths are context a violation carries, not separate failures, so
`ByPath` does not match them and `Paths` lists each primary path once in
first-violation order.

**Metadata and ordering.** `Metadata` is derived, never hand-written: paths,
groups and message from the constraint, rule name, parameters and keywords from
the constructor that built it. `Schema.Metadata` returns metadata in insertion
order, and each entry is identical across runs because parameters are canonical
text and no map is involved. `Schema.Validate` returns a report whose violations
follow insertion order, then rule order within a check; `Report.Paths` returns each
path once, in first-violation order.

**Concurrency.** A `Schema` is immutable once construction finishes: `Add` is a
configuration step, and `Validate` is safe to call from many goroutines after it.
No method mutates shared state or caches a result.

**Construction.** `Add` calls `Validate` on every check and stores none of them
when one is malformed, so a schema that exists is a schema that can run.
`Constraint.Validate` checks the path, the name, the message key, the groups and
the rule-specific parameters: `length` needs `0 <= min <= max`, `range` needs
`min <= max`, `pattern` is compiled at construction and rejects a malformed
expression there, and `enum` rejects an empty value list.

### 8. Error model

No function panics on input. Three kinds of failure stay separate:

1. **A malformed constraint** is a programming error reported where it is built:
   `Pattern` returns it, `Constraint.Validate` and `CrossField.Validate` return it,
   and `Schema.Add` propagates it. It wraps `ErrInvalid`, so a caller tests
   `errors.Is(err, validator.ErrInvalid)` without matching strings.
2. **A failed validation** is data, not a Go error: `Constraint.Check` and
   `Schema.Validate` return violations. `Report.Err` converts them to the
   `Violations` slice, which implements `error` and works with `errors.As`, so a
   handler that wants one error value gets one and a caller that wants the list
   keeps the list.
3. **An invalid presence** is reported as a violation with rule `presence`
   rather than an error, because it describes a caller's field, not a broken
   constraint. `Presence.Validate` is available where a constructor wants to
   reject it earlier.

`Violation.Error` renders one line — path, rule, message key — and never the
value, because a value may be a secret. `Detail` carries the rule's own text and
is for logs and tests, not for end users; the message key is what a user-facing
layer resolves.

Validation failures are not `contracts.Diagnostic` values. A diagnostic is an
analysis report with a code, severity and symbol; a violation is the result of
asking whether one value is acceptable. The HTTP layer maps one to the other; this
package does not invent the mapping.

### 9. Allowed ecosystem dependencies

`contracts`, matching the specification §2 row for `validator`:

| Component | Allowed direct ecosystem dependencies |
|---|---|
| `validator` | `contracts` |

The root package imports only `cmp`, `errors`, `fmt`, `regexp`, `slices`,
`strconv`, `strings` and `unicode/utf8`, so the core stays a leaf a caller can
adopt without the ecosystem. None of those is an I/O package, and validation
never opens a network connection, a file or a clock. The `descriptor` package is
the only consumer of `contracts`, and it needs nothing else: a descriptor is an
identifier, a schema version, a source span, an evidence category and the
constraint metadata above.

No optional adapter exists, matching the table. Nothing may import
`github.com/concertalis/concertalis` on this module's behalf. Until `contracts`
is published, development wires it with a local `replace` in `go.mod`; the
v0.1.0 tag is local and keeps that `replace`, so it builds from a checkout beside
`../contracts`. The publishing change, which belongs to the umbrella publish
task, drops the `replace` and depends on the published version.

### 10. Descriptor node kinds exported to the intelligence graph

One node kind: `validator`, spelled `NodeKindValidator` from specification §12.1.
It is the literal string `"validator"`, and it is the same name `intelligence`
declares as `NodeValidator`; the descriptor task cross-checks the literal against
`../intelligence/docs/adr/0001-public-contract.md` rather than importing that
module, because the dependency table does not allow it.

No edge kinds. A constraint does not invent a relationship: an `intelligence`
analyzer that resolves a schema to a DTO adds the `validates` edge with its own
evidence, and this package publishes the node, not the topology.

Descriptors are static facts only, so the evidence category is one of
`verified static`, `declared` or `inferred`. This package never emits
`observed runtime` or `unknown`, because it analyses declarations and produces no
runtime observations.

Every descriptor carries a `contracts.QualifiedID`, a `contracts.SchemaVersion`, a source
span and an evidence category. The intelligence ADR's v0.1.0 `Node` carries only
an ID, a kind and a name, and says the remaining fields arrive with the extractor;
this ADR does not assume fields that record does not publish. The descriptor
carries the span and evidence, and the extractor maps it into whatever `Node`
grows.

### 11. Milestone and compatibility

v0.1.0 lands at M2 with the constraints, the metadata and the descriptor package.
The package clause is frozen at the first tagged release, per governance ADR 0002.
An added identifier or field is a minor version; a removal, a signature change or
a semantic change to presence handling is a major version, because `http` and
`forms` will have written against it.

## Non-goals

- **Struct tags and reflection.** The package never reads a tag and never
  reflects over a value. A generated binder can emit accessors later, and it will
  have to earn its place with its own ADR; starting with reflection would make the
  compile-time guarantee above impossible to add afterwards.
- **Container sizes, maps and time.** `Length` is for strings and `Range` for
  `cmp.Ordered`; slice length, map length and `time.Time` ordering are custom rules
  in v0.1.0. Widening the built-ins is additive and can wait for a consumer that
  needs it.
- **JSON Schema generation.** `Metadata.SchemaKeywords` tells a generator what it
  can enforce. Emitting the schema belongs to `openapi`; this package does not
  depend on it and does not render.
- **Message rendering and catalogs.** A constraint carries a key and canonical
  parameters. `translation` owns catalogs and locales.
- **A global rule registry.** Named rules are values built by the caller. A
  process-wide table is a service locator and a hidden dependency.
- **Implicit I/O.** No database, network, clock, environment or context. A rule
  that needs external data receives the result as a value from the application
  service that owns the lookup.
- **Diagnostics and severities.** `contracts` owns the diagnostic shape. This
  package reports violations and leaves transport and presentation to `http` and
  `forms`.
- **DTO decoding and binding.** Reading a request body, tracking which JSON keys
  were present, and converting wire types to domain types belong to the transport
  layer. That layer supplies `Presence` to this package, which is why presence is a
  first-class value here.

## Consequences

A consumer writes an accessor per validated field, and the compiler checks that
the accessor and the constraint agree on the type. That is more code than a struct
tag, and it is the code that makes missing-versus-zero a decision the caller has
to make explicitly instead of a default the library guesses.

Because metadata is derived from the constructors, a new built-in rule cannot ship
without a name, a message key and its schema keywords, and a custom rule cannot
pretend to be generatable. The OpenAPI generator and the form renderer read the
same values the validator runs, so the three cannot drift silently.

The descriptor package is the only place `contracts` enters, which keeps the
release dependency visible in one file and one `go.mod` line. If `contracts`
changes its identifier or version types, exactly one package in this module has to
follow.

## Specification examples

§4 contains one Go example, the `router.Post[CreateRequest, UserResponse]` call,
and it belongs to `http`, not to this component. The Validator paragraph is prose.
There is therefore no specification example for this component to compile: nothing
is amended here, and the probe compiles this ADR's sketch instead. The probe task
re-read §4 to confirm that, and found no other Go sample in §2, §4 or §12.1 that
names this component. If a later
revision of the specification adds a Go sample for Validator, it is compiled in
`internal/probe` or amended here in the same change.

## Validation

```console
$ test -s docs/adr/0001-public-contract.md
$ go vet ./...
$ go test -race ./...
$ xdrun ci
```

The first command is the plan's check that this record is not empty. The second
and third pass once `internal/probe` compiles this sketch. `xdrun ci` runs the
whole gate, including the strict documentation build that renders this page.

## Revision history

Amendments made while implementing the constraints wave. Each one is additive and
recorded here so section 6 remains the single list of the exported surface.

- **2026-12-02 — `PresenceUnspecified` is exported.** Section 3 already named it
  as the zero value, but section 6 did not declare it. It is now
  `PresenceUnspecified Presence = iota`, with the other three states following.
- **2026-12-02 — `length` counts code points.** The rule counts Unicode code
  points, matching `minLength` and `maxLength`, rather than bytes; section 9
  names `unicode/utf8`.
- **2026-12-02 — `range` is runtime-only off numbers.** The signature stays
  `Range[T cmp.Ordered]`, but only numeric bounds carry `minimum` and
  `maximum`; a string range carries no keyword and reports runtime-only.
- **2026-12-02 — bracket indices repeat.** A path segment may carry more than one
  index (`matrix[0][1]`), which `Parent` already implied and `ParsePath` now
  accepts.
- **2026-12-02 — the descriptor sketch matches the package.** Section 6 wrote the
  placeholder `contracts.ID` and a local `Source`; neither exists. The record now
  uses `contracts.QualifiedID` and `contracts.SourceSpan`, and the wire
  `Constraint` type that pins the snake_case JSON alongside its golden file.
- **2026-12-02 — three implicit semantics are recorded.** `Over` replaces the path
  list and `Over()` with no paths is malformed (section 7); `Report.Paths` and
  `ByPath` index `Violation.Path` only, with `Related` as context (section 7); and
  naming any group excludes `DefaultGroup`, which must be named explicitly
  (section 5).
- **2026-12-02 — the local tag keeps the `replace`.** `contracts` is unpublished,
  so the v0.1.0 tag builds from a checkout beside `../contracts`; dropping the
  `replace` belongs to the publish task, not to this tag (section 9).
- **2026-12-03 — the descriptor ID is a kind-prefixed string.** `Descriptor.ID`
  is a `string` and `New` takes a name instead of a `contracts.QualifiedID`. The
  qualified identifier admits only a lowercase alphabet in each part, so a
  validator named after a Go type could not be published under its own spelling,
  and the "one identifier form" argument above only held while every subject was
  an authored lowercase name. Container ADR 0003 §4 fixes the grammar
  (`validator:create-user`); `Validate` now also requires the prefix to name the
  kind. This changes an exported signature, so it is a v0.2.0 change.
- **2026-12-22 — breaking changes before v1.0 are minor versions.** Section 11
  called a removal, a signature change or a semantic change to presence handling
  a major version. That rule applies from v1.0. Until then such a change is a
  minor version, and the changelog marks it as breaking; v0.2.0 is the first.
