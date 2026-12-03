package validator

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// MessageKey identifies a localized message. It is a key, never prose, so this
// package ships no sentence a user reads and `translation` owns the catalogs.
type MessageKey string

const (
	// MessageRequired is reported when a required field is missing or null.
	MessageRequired MessageKey = "validator.required"
	// MessageLength is reported when a string length is outside its bounds.
	MessageLength MessageKey = "validator.length"
	// MessageRange is reported when an ordered value is outside its bounds.
	MessageRange MessageKey = "validator.range"
	// MessagePattern is reported when a string does not match a pattern.
	MessagePattern MessageKey = "validator.pattern"
	// MessageEnum is reported when a value is not in the allowed set.
	MessageEnum MessageKey = "validator.enum"
	// MessageCustom is reported by a rule built with New.
	MessageCustom MessageKey = "validator.custom"
	// MessageCrossField is reported by a rule over more than one field.
	MessageCrossField MessageKey = "validator.cross_field"
	// MessagePresence is reported when a caller did not state a field's presence.
	MessagePresence MessageKey = "validator.presence"
)

// Param is one named rule argument in canonical text.
type Param struct {
	Name  string
	Value string
}

// Params is an ordered list of rule arguments. Order is the constructor's, not
// a map's, so metadata output is byte-stable.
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

// --- Metadata ------------------------------------------------------------

// Metadata is the machine-readable description of one constraint: the paths it
// applies to, the rule name a report uses, the message key a renderer resolves,
// the canonical parameters, the groups and the JSON Schema keywords that can
// enforce it.
//
// It is derived from a constructor, never hand-written, so a rule cannot ship
// without a name, a message key and an honest statement of what a generator can
// enforce.
type Metadata struct {
	Paths          []FieldPath
	Rule           string
	Message        MessageKey
	Params         Params
	Groups         []string
	SchemaKeywords []string
}

// RuntimeOnly reports a rule no JSON Schema keyword can enforce. A custom rule
// built with New always reports true, and so does a built-in whose parameters a
// schema cannot express, such as Range over strings.
func (m Metadata) RuntimeOnly() bool {
	return len(m.SchemaKeywords) == 0
}

// Validate reports a malformed rule name, message key, path, group or
// parameter. Every failure wraps ErrInvalid.
func (m Metadata) Validate() error {
	if m.Rule == "" {
		return fmt.Errorf("%w: metadata has no rule name", ErrInvalid)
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
	if err := m.validateParams(); err != nil {
		return fmt.Errorf("%w: rule %q: %w", ErrInvalid, m.Rule, err)
	}
	return nil
}

// validateParams checks the parameters the built-in rules require. An unknown
// rule name is a caller's own rule, whose parameters this package cannot check.
func (m Metadata) validateParams() error {
	switch m.Rule {
	case rulePresence, ruleRequired:
		if len(m.Params) != 0 {
			return fmt.Errorf("%s takes no parameters", m.Rule)
		}
	case ruleLength:
		low, okLow := intParam(m.Params, "min")
		high, okHigh := intParam(m.Params, "max")
		if !okLow || !okHigh {
			return errors.New("length needs integer min and max")
		}
		if low < 0 || low > high {
			return fmt.Errorf("length needs 0 <= min <= max, got [%d, %d]", low, high)
		}
	case ruleRange:
		low, okLow := m.Params.Get("min")
		high, okHigh := m.Params.Get("max")
		if !okLow || !okHigh || low.Value == "" || high.Value == "" {
			return errors.New("range needs min and max")
		}
		if inverted(low.Value, high.Value) {
			return fmt.Errorf("range needs min <= max, got [%s, %s]", low.Value, high.Value)
		}
	case rulePattern:
		expr, ok := m.Params.Get("pattern")
		if !ok || expr.Value == "" {
			return errors.New("pattern needs a pattern")
		}
		if _, err := regexp.Compile(expr.Value); err != nil {
			return fmt.Errorf("pattern %q: %w", expr.Value, err)
		}
	case ruleEnum:
		if countParams(m.Params, "value") == 0 {
			return errors.New("enum needs at least one value")
		}
	}
	return nil
}

// Metadata describes the constraint. Paths, groups and message come from the
// constraint; the rule name, parameters and keywords come from the constructor
// that built it.
func (c Constraint[T]) Metadata() Metadata {
	return Metadata{
		Paths:          c.Paths(),
		Rule:           c.spec.name,
		Message:        c.spec.message,
		Params:         slices.Clone(c.spec.params),
		Groups:         c.Groups(),
		SchemaKeywords: slices.Clone(c.spec.keywords),
	}
}

// --- Helpers -------------------------------------------------------------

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

// inverted reports low > high when both bounds are numbers. A bound that is not
// numeric, such as a string range, is left to the rule that owns it.
func inverted(low, high string) bool {
	lowValue, errLow := strconv.ParseFloat(low, 64)
	highValue, errHigh := strconv.ParseFloat(high, 64)
	if errLow != nil || errHigh != nil {
		return false
	}
	return lowValue > highValue
}
