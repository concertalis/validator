// Package probe holds a compiling translation of the v0.1.0 API sketch in
// docs/adr/0001-public-contract.md. It exists so the proposed signatures are
// checked by the toolchain before the real package is written; it is not the
// library, and it is deleted when the library lands.
package probe

import (
	"cmp"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrInvalid is wrapped by every malformed constraint, path or presence.
var ErrInvalid = errors.New("validator: invalid constraint")

// DefaultGroup is the group an ungrouped constraint belongs to.
const DefaultGroup = "default"

const (
	rulePresence = "presence"
	ruleRequired = "required"
	ruleLength   = "length"
	ruleRange    = "range"
	rulePattern  = "pattern"
	ruleEnum     = "enum"
)

// --- Presence ------------------------------------------------------------

// Presence says what the caller knew about a field before validation.
type Presence uint8

const (
	// PresenceUnspecified means the caller did not say what was known.
	PresenceUnspecified Presence = iota
	// PresenceAbsent means the input did not contain the field.
	PresenceAbsent
	// PresenceNull means the input contained an explicit null.
	PresenceNull
	// PresencePresent means the input contained a value, including the zero value.
	PresencePresent
)

// String renders the presence as a lower-case name.
func (p Presence) String() string {
	switch p {
	case PresenceAbsent:
		return "absent"
	case PresenceNull:
		return "null"
	case PresencePresent:
		return "present"
	default:
		return "unspecified"
	}
}

// Validate reports a presence outside the three defined states.
func (p Presence) Validate() error {
	switch p {
	case PresenceAbsent, PresenceNull, PresencePresent:
		return nil
	default:
		return fmt.Errorf("%w: unknown presence %d", ErrInvalid, p)
	}
}

// --- Field paths ---------------------------------------------------------

// FieldPath names the part of a value a constraint applies to.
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

// Child appends a field name. It does not validate what it appends.
func (p FieldPath) Child(name string) FieldPath {
	if p.IsRoot() {
		return FieldPath(name)
	}
	return p + "." + FieldPath(name)
}

// Index appends an element index. It does not validate the index.
func (p FieldPath) Index(i int) FieldPath {
	return FieldPath(string(p) + "[" + strconv.Itoa(i) + "]")
}

// Parent returns the containing path and false at the root.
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

// Validate checks every segment against the path grammar.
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

// validateSegment checks one field name with optional bracketed indices.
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

// Present reports a supplied value.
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

// Rule checks one value and explains a failure, or returns nil.
type Rule[T any] func(value T) error

// --- Messages and metadata -----------------------------------------------

// MessageKey identifies a localized message; it is never prose.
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

// Param is one named rule argument in canonical text.
type Param struct {
	Name  string
	Value string
}

// Params is an ordered list of rule arguments.
type Params []Param

// Get returns the first parameter with the given name.
func (p Params) Get(name string) (Param, bool) {
	for _, param := range p {
		if param.Name == name {
			return param, true
		}
	}
	return Param{}, false
}

// Metadata is the machine-readable description of one constraint.
type Metadata struct {
	Paths          []FieldPath
	Rule           string
	Message        MessageKey
	Params         Params
	Groups         []string
	SchemaKeywords []string
}

// RuntimeOnly reports a rule no JSON Schema keyword can enforce.
func (m Metadata) RuntimeOnly() bool {
	return len(m.SchemaKeywords) == 0
}

// Validate reports a malformed rule name, message, path, group or parameter.
func (m Metadata) Validate() error {
	if m.Rule == "" {
		return fmt.Errorf("%w: empty rule name", ErrInvalid)
	}
	if m.Message == "" {
		return fmt.Errorf("%w: rule %q has no message key", ErrInvalid, m.Rule)
	}
	if len(m.Paths) == 0 {
		return fmt.Errorf("%w: rule %q has no path", ErrInvalid, m.Rule)
	}
	for _, path := range m.Paths {
		if err := path.Validate(); err != nil {
			return err
		}
	}
	if err := validateGroups(m.Groups); err != nil {
		return fmt.Errorf("%w: rule %q: %w", ErrInvalid, m.Rule, err)
	}
	return m.validateParams()
}

// validateParams checks the parameters the built-in rules require.
func (m Metadata) validateParams() error {
	switch m.Rule {
	case rulePresence:
		if len(m.Params) != 0 {
			return fmt.Errorf("%w: rule %q takes no parameters", ErrInvalid, m.Rule)
		}
	case ruleRequired:
		if len(m.Params) != 0 {
			return fmt.Errorf("%w: rule %q takes no parameters", ErrInvalid, m.Rule)
		}
	case ruleLength:
		low, okLow := intParam(m.Params, "min")
		high, okHigh := intParam(m.Params, "max")
		if !okLow || !okHigh {
			return fmt.Errorf("%w: rule %q needs integer min and max", ErrInvalid, m.Rule)
		}
		if low < 0 || low > high {
			return fmt.Errorf("%w: rule %q needs 0 <= min <= max", ErrInvalid, m.Rule)
		}
	case ruleRange:
		low, okLow := m.Params.Get("min")
		high, okHigh := m.Params.Get("max")
		if !okLow || !okHigh || low.Value == "" || high.Value == "" {
			return fmt.Errorf("%w: rule %q needs min and max", ErrInvalid, m.Rule)
		}
		if inverted(low.Value, high.Value) {
			return fmt.Errorf("%w: rule %q needs min <= max", ErrInvalid, m.Rule)
		}
	case rulePattern:
		pattern, ok := m.Params.Get("pattern")
		if !ok || pattern.Value == "" {
			return fmt.Errorf("%w: rule %q needs a pattern", ErrInvalid, m.Rule)
		}
	case ruleEnum:
		if countParams(m.Params, "value") == 0 {
			return fmt.Errorf("%w: rule %q needs at least one value", ErrInvalid, m.Rule)
		}
	}
	return nil
}

// intParam reads an integer parameter.
func intParam(params Params, name string) (int, bool) {
	param, ok := params.Get(name)
	if !ok {
		return 0, false
	}
	value, err := strconv.Atoi(param.Value)
	if err != nil {
		return 0, false
	}
	return value, true
}

// countParams counts the parameters with the given name.
func countParams(params Params, name string) int {
	count := 0
	for _, param := range params {
		if param.Name == name {
			count++
		}
	}
	return count
}

// inverted reports low > high when both bounds are exact decimals. A bound that
// is not numeric, such as a lexicographic string bound, is left to the rule.
func inverted(low, high string) bool {
	lowRat, okLow := new(big.Rat).SetString(low)
	if !okLow {
		return false
	}
	highRat, okHigh := new(big.Rat).SetString(high)
	if !okHigh {
		return false
	}
	return lowRat.Cmp(highRat) > 0
}

// --- Constraints ---------------------------------------------------------

// Constraint is one rule over one field, with the metadata a generator reads.
type Constraint[T any] struct {
	path     FieldPath
	name     string
	message  MessageKey
	groups   []string
	params   Params
	rule     Rule[T]
	keywords []string
	required bool
}

// New builds a custom constraint. A custom rule is always runtime-only.
func New[T any](path FieldPath, name string, rule Rule[T]) Constraint[T] {
	return Constraint[T]{
		path:    path,
		name:    name,
		groups:  []string{DefaultGroup},
		message: MessageCustom,
		rule:    rule,
	}
}

// Required rejects an absent or null field and accepts a present zero value.
func Required[T any](path FieldPath) Constraint[T] {
	return Constraint[T]{
		path:     path,
		name:     ruleRequired,
		groups:   []string{DefaultGroup},
		message:  MessageRequired,
		keywords: []string{"required"},
		required: true,
		rule:     func(T) error { return nil },
	}
}

// Length checks the number of Unicode code points in a string value.
func Length[T ~string](path FieldPath, minLen, maxLen int) Constraint[T] {
	return Constraint[T]{
		path:     path,
		name:     ruleLength,
		groups:   []string{DefaultGroup},
		message:  MessageLength,
		params:   Params{{Name: "min", Value: strconv.Itoa(minLen)}, {Name: "max", Value: strconv.Itoa(maxLen)}},
		keywords: []string{"minLength", "maxLength"},
		rule: func(value T) error {
			length := utf8.RuneCountInString(string(value))
			if length < minLen || length > maxLen {
				return fmt.Errorf("length %d is outside [%d, %d]", length, minLen, maxLen)
			}
			return nil
		},
	}
}

// Range checks an ordered value against inclusive bounds.
func Range[T cmp.Ordered](path FieldPath, low, high T) Constraint[T] {
	return Constraint[T]{
		path:     path,
		name:     ruleRange,
		groups:   []string{DefaultGroup},
		message:  MessageRange,
		params:   Params{{Name: "min", Value: canonicalValue(low)}, {Name: "max", Value: canonicalValue(high)}},
		keywords: numericKeywords(low),
		rule: func(value T) error {
			if cmp.Compare(value, low) < 0 || cmp.Compare(value, high) > 0 {
				return fmt.Errorf("value is outside [%s, %s]", canonicalValue(low), canonicalValue(high))
			}
			return nil
		},
	}
}

// Pattern compiles expr and checks a string against it.
func Pattern(path FieldPath, expr string) (Constraint[string], error) {
	compiled, err := regexp.Compile(expr)
	if err != nil {
		return Constraint[string]{}, fmt.Errorf("%w: pattern %q: %w", ErrInvalid, expr, err)
	}
	return Constraint[string]{
		path:     path,
		name:     rulePattern,
		groups:   []string{DefaultGroup},
		message:  MessagePattern,
		params:   Params{{Name: "pattern", Value: expr}},
		keywords: []string{"pattern"},
		rule: func(value string) error {
			if !compiled.MatchString(value) {
				return errors.New("value does not match the pattern")
			}
			return nil
		},
	}, nil
}

// Enum checks a comparable value against a closed set.
func Enum[T comparable](path FieldPath, allowed ...T) Constraint[T] {
	params := make(Params, 0, len(allowed))
	for _, value := range allowed {
		params = append(params, Param{Name: "value", Value: fmt.Sprint(value)})
	}
	return Constraint[T]{
		path:     path,
		name:     ruleEnum,
		groups:   []string{DefaultGroup},
		message:  MessageEnum,
		params:   params,
		keywords: []string{"enum"},
		rule: func(value T) error {
			if !slices.Contains(allowed, value) {
				return fmt.Errorf("value %v is not in the allowed set", value)
			}
			return nil
		},
	}
}

// Paths returns the field this constraint applies to.
func (c Constraint[T]) Paths() []FieldPath {
	return []FieldPath{c.path}
}

// Groups returns the groups this constraint belongs to.
func (c Constraint[T]) Groups() []string {
	return slices.Clone(c.groups)
}

// In replaces the constraint's groups. With no groups it belongs to the default.
func (c Constraint[T]) In(groups ...string) Constraint[T] {
	c.groups = normalizeGroups(groups)
	return c
}

// WithMessage replaces the message key.
func (c Constraint[T]) WithMessage(key MessageKey) Constraint[T] {
	c.message = key
	return c
}

// Check runs the constraint against one field.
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
		if !c.required {
			return nil
		}
		return Violations{{
			Path:    c.path,
			Rule:    c.name,
			Message: c.message,
			Detail:  "field is " + field.Presence.String(),
		}}
	case PresencePresent:
		if c.rule == nil {
			return Violations{{
				Path:    c.path,
				Rule:    c.name,
				Message: c.message,
				Detail:  "constraint has no rule",
			}}
		}
		if err := c.rule(field.Value); err != nil {
			return Violations{{
				Path:    c.path,
				Rule:    c.name,
				Message: c.message,
				Detail:  err.Error(),
			}}
		}
	}
	return nil
}

// Validate reports a malformed constraint.
func (c Constraint[T]) Validate() error {
	if c.rule == nil {
		return fmt.Errorf("%w: constraint %q has no rule", ErrInvalid, c.name)
	}
	return c.Metadata().Validate()
}

// Metadata describes the constraint.
func (c Constraint[T]) Metadata() Metadata {
	return Metadata{
		Paths:          c.Paths(),
		Rule:           c.name,
		Message:        c.message,
		Params:         slices.Clone(c.params),
		Groups:         c.Groups(),
		SchemaKeywords: slices.Clone(c.keywords),
	}
}

// --- Cross-field rules ---------------------------------------------------

// CrossField is a rule over a whole value that no single field can decide.
type CrossField[T any] struct {
	name    string
	message MessageKey
	paths   []FieldPath
	rule    func(value T) error
	groups  []string
}

// NewCross builds a cross-field rule.
func NewCross[T any](name string, rule func(value T) error) CrossField[T] {
	return CrossField[T]{
		name:    name,
		groups:  []string{DefaultGroup},
		message: MessageCrossField,
		rule:    rule,
	}
}

// Over records the paths involved. The first is the violation's primary path.
func (c CrossField[T]) Over(paths ...FieldPath) CrossField[T] {
	c.paths = slices.Clone(paths)
	return c
}

// In replaces the rule's groups.
func (c CrossField[T]) In(groups ...string) CrossField[T] {
	c.groups = normalizeGroups(groups)
	return c
}

// WithMessage replaces the message key.
func (c CrossField[T]) WithMessage(key MessageKey) CrossField[T] {
	c.message = key
	return c
}

// Paths returns the involved paths, or the root path when none was recorded.
func (c CrossField[T]) Paths() []FieldPath {
	if len(c.paths) == 0 {
		return []FieldPath{RootPath()}
	}
	return slices.Clone(c.paths)
}

// Groups returns the groups this rule belongs to.
func (c CrossField[T]) Groups() []string {
	return slices.Clone(c.groups)
}

// Validate reports a malformed cross-field rule.
func (c CrossField[T]) Validate() error {
	if c.rule == nil {
		return fmt.Errorf("%w: cross-field rule %q has no rule", ErrInvalid, c.name)
	}
	return c.Metadata().Validate()
}

// Run executes the rule against the whole value.
func (c CrossField[T]) Run(value T) Violations {
	paths := c.Paths()
	if c.rule == nil {
		return Violations{{
			Path:    paths[0],
			Rule:    c.name,
			Message: c.message,
			Detail:  "cross-field rule has no rule",
		}}
	}
	if err := c.rule(value); err != nil {
		return Violations{{
			Path:    paths[0],
			Related: paths[1:],
			Rule:    c.name,
			Message: c.message,
			Detail:  err.Error(),
		}}
	}
	return nil
}

// Metadata describes the cross-field rule.
func (c CrossField[T]) Metadata() Metadata {
	return Metadata{
		Paths:   c.Paths(),
		Rule:    c.name,
		Message: c.message,
		Groups:  c.Groups(),
	}
}

// --- Schema and binding --------------------------------------------------

// Check is one constraint or cross-field rule a schema can run.
type Check[T any] interface {
	Paths() []FieldPath
	Groups() []string
	Validate() error
	Run(value T) Violations
	Metadata() Metadata
}

// bound is a constraint together with the accessor that reads its field.
type bound[S, F any] struct {
	read       func(S) Field[F]
	constraint Constraint[F]
}

// Paths returns the constrained field.
func (b bound[S, F]) Paths() []FieldPath {
	return b.constraint.Paths()
}

// Groups returns the constraint's groups.
func (b bound[S, F]) Groups() []string {
	return b.constraint.Groups()
}

// Validate reports a malformed constraint.
func (b bound[S, F]) Validate() error {
	return b.constraint.Validate()
}

// Run reads the field and checks it.
func (b bound[S, F]) Run(value S) Violations {
	return b.constraint.Check(b.read(value))
}

// Metadata describes the constraint.
func (b bound[S, F]) Metadata() Metadata {
	return b.constraint.Metadata()
}

// Bind attaches a constraint to the accessor that reads its field from S.
func Bind[S, F any](c Constraint[F], read func(S) Field[F]) Check[S] {
	return bound[S, F]{constraint: c, read: read}
}

// Schema is a named set of checks for one value type.
type Schema[T any] struct {
	name   string
	checks []Check[T]
}

// NewSchema builds an empty schema.
func NewSchema[T any](name string) *Schema[T] {
	return &Schema[T]{name: name}
}

// Name returns the schema name.
func (s *Schema[T]) Name() string {
	return s.name
}

// Add validates each check and appends all of them, or none.
func (s *Schema[T]) Add(checks ...Check[T]) error {
	for _, check := range checks {
		if check == nil {
			return fmt.Errorf("%w: schema %q: nil check", ErrInvalid, s.name)
		}
		if err := check.Validate(); err != nil {
			return fmt.Errorf("schema %q: %w", s.name, err)
		}
	}
	s.checks = append(s.checks, checks...)
	return nil
}

// Validate runs the selected groups in insertion order.
func (s *Schema[T]) Validate(value T, groups ...string) Report {
	selected := normalizeGroups(groups)
	var report Report
	for _, check := range s.checks {
		if !intersects(check.Groups(), selected) {
			continue
		}
		report.Violations = append(report.Violations, check.Run(value)...)
	}
	return report
}

// Metadata describes every check in insertion order.
func (s *Schema[T]) Metadata() []Metadata {
	out := make([]Metadata, 0, len(s.checks))
	for _, check := range s.checks {
		out = append(out, check.Metadata())
	}
	return out
}

// --- Violations and reports ---------------------------------------------

// Violation is one failed constraint.
type Violation struct {
	Path    FieldPath
	Rule    string
	Message MessageKey
	Detail  string
	Related []FieldPath
}

// Error renders one line: path, rule and message key. It never renders a value.
func (v Violation) Error() string {
	return v.Path.String() + ": " + v.Rule + " (" + string(v.Message) + ")"
}

// Violations is a failed validation. It implements error.
type Violations []Violation

// Error renders the first violation and the remaining count.
func (vs Violations) Error() string {
	if len(vs) == 0 {
		return "validator: no violations"
	}
	if len(vs) == 1 {
		return vs[0].Error()
	}
	return vs[0].Error() + " (and " + strconv.Itoa(len(vs)-1) + " more)"
}

// Report is the result of one validation run.
type Report struct {
	Violations Violations
}

// OK reports a run with no violations.
func (r Report) OK() bool {
	return len(r.Violations) == 0
}

// Err returns nil, or the violations as an error.
func (r Report) Err() error {
	if len(r.Violations) == 0 {
		return nil
	}
	return r.Violations
}

// ByPath returns the violations for one path, in order.
func (r Report) ByPath(path FieldPath) Violations {
	var out Violations
	for _, violation := range r.Violations {
		if violation.Path == path {
			out = append(out, violation)
		}
	}
	return out
}

// Paths returns each violated path once, in first-violation order.
func (r Report) Paths() []FieldPath {
	out := make([]FieldPath, 0, len(r.Violations))
	seen := make(map[FieldPath]struct{}, len(r.Violations))
	for _, violation := range r.Violations {
		if _, ok := seen[violation.Path]; ok {
			continue
		}
		seen[violation.Path] = struct{}{}
		out = append(out, violation.Path)
	}
	return out
}

// --- Helpers -------------------------------------------------------------

// normalizeGroups returns the given groups, or the default group when none.
func normalizeGroups(groups []string) []string {
	if len(groups) == 0 {
		return []string{DefaultGroup}
	}
	return slices.Clone(groups)
}

// intersects reports whether any of a is in b.
func intersects(a, b []string) bool {
	for _, left := range a {
		if slices.Contains(b, left) {
			return true
		}
	}
	return false
}

// canonicalValue renders an ordered value as canonical text.
func canonicalValue[T cmp.Ordered](value T) string {
	switch typed := any(value).(type) {
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

// numericKeywords reports the JSON Schema keywords that can enforce a range
// over the bound's type. Only numbers have them; minimum and maximum do not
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

// validateGroups rejects an empty or duplicate group name.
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
