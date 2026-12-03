package validator_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/concertalis/validator"
)

// --- Missing versus zero -------------------------------------------------

func TestMissingIsNotZero(t *testing.T) {
	path := validator.FieldPath("name")
	required := validator.Required[string](path)
	length := validator.Length[string](path, 1, 64)

	// A missing field on a required constraint fails because it is required.
	missing := requireOne(t, required.Check(validator.Absent[string]()))
	if missing.Rule != "required" || missing.Message != validator.MessageRequired {
		t.Fatalf("missing field = %+v, want rule required with %s", missing, validator.MessageRequired)
	}

	// A supplied empty string is a value, so Required passes it and Length
	// rejects it for its length. The two failures are different facts.
	zero := requireOne(t, length.Check(validator.Present("")))
	if zero.Rule != "length" || zero.Message != validator.MessageLength {
		t.Fatalf("zero field = %+v, want rule length with %s", zero, validator.MessageLength)
	}
	if missing.Error() == zero.Error() {
		t.Fatalf("missing and zero produced the same violation: %q", missing.Error())
	}

	if got := required.Check(validator.Present("")); len(got) != 0 {
		t.Fatalf("Required.Check(present zero) = %v, want no violations", got)
	}
	if got := length.Check(validator.Absent[string]()); len(got) != 0 {
		t.Fatalf("Length.Check(absent) = %v, want no violations", got)
	}
}

func TestPresenceStates(t *testing.T) {
	present := validator.Present("")
	absent := validator.Absent[string]()
	null := validator.Null[string]()

	if !absent.IsAbsent() {
		t.Fatal("Absent().IsAbsent() = false, want true")
	}
	if null.IsAbsent() {
		t.Fatal("Null().IsAbsent() = true, want false: a null field is not absent")
	}
	if present.IsAbsent() {
		t.Fatal(`Present("").IsAbsent() = true, want false`)
	}

	required := validator.Required[string]("name")
	for name, field := range map[string]validator.Field[string]{"absent": absent, "null": null} {
		got := required.Check(field)
		if len(got) != 1 || got[0].Rule != "required" {
			t.Fatalf("Required.Check(%s) = %v, want one required violation", name, got)
		}
		if want := "field is " + name; got[0].Detail != want {
			t.Fatalf("Required.Check(%s).Detail = %q, want %q", name, got[0].Detail, want)
		}
	}

	// A non-required constraint skips absent and null alike.
	length := validator.Length[string]("name", 1, 64)
	for name, field := range map[string]validator.Field[string]{"absent": absent, "null": null} {
		if got := length.Check(field); len(got) != 0 {
			t.Fatalf("Length.Check(%s) = %v, want no violations", name, got)
		}
	}
}

func TestUnspecifiedPresenceIsRejected(t *testing.T) {
	// A Field built without saying what was known is the failure this package
	// exists to prevent: it must not be read as absent.
	unspecified := validator.Field[string]{Value: "x"}

	ran := false
	custom := validator.New("name", "custom", func(string) error {
		ran = true
		return nil
	})
	constraints := map[string]validator.Constraint[string]{
		"required": validator.Required[string]("name"),
		"length":   validator.Length[string]("name", 1, 64),
		"custom":   custom,
	}
	for name, constraint := range constraints {
		got := constraint.Check(unspecified)
		if len(got) != 1 {
			t.Fatalf("%s.Check(unspecified) = %v, want one presence violation", name, got)
		}
		if got[0].Rule != "presence" || got[0].Message != validator.MessagePresence {
			t.Fatalf("%s.Check(unspecified) = %+v, want rule presence with %s", name, got[0], validator.MessagePresence)
		}
		if !strings.Contains(got[0].Detail, "unknown presence") {
			t.Fatalf("%s.Check(unspecified).Detail = %q, want an unknown-presence description", name, got[0].Detail)
		}
	}
	if ran {
		t.Fatal("a rule ran for an unspecified presence, want the presence rejected before the rule")
	}
}

func TestPresentZeroIsAValue(t *testing.T) {
	if got := validator.Required[int]("age").Check(validator.Present(0)); len(got) != 0 {
		t.Fatalf("Required.Check(present 0) = %v, want no violations", got)
	}
	if got := validator.Required[bool]("active").Check(validator.Present(false)); len(got) != 0 {
		t.Fatalf("Required.Check(present false) = %v, want no violations", got)
	}

	// A present zero reaches the rule, where it may legitimately fail. That is
	// different from an absent field, which never reaches the rule.
	age := validator.Range[int]("age", 18, 120)
	if got := age.Check(validator.Present(0)); len(got) != 1 || got[0].Rule != "range" {
		t.Fatalf("Range.Check(present 0) = %v, want one range violation", got)
	}
	if got := age.Check(validator.Absent[int]()); len(got) != 0 {
		t.Fatalf("Range.Check(absent) = %v, want no violations", got)
	}
}

// --- Group selection -----------------------------------------------------

// labelled pairs a constraint with the name a test can read back. Schema, which
// runs a selected group, lands with the schema task; this wave owns the group
// membership that selection reads.
type labelled struct {
	label      string
	constraint validator.Constraint[string]
}

// selected reproduces the documented selection rule over the public Groups()
// result: a run names groups and only constraints that name one of them run, in
// insertion order.
func selected(group string, checks []labelled) []string {
	var labels []string
	for _, check := range checks {
		if slices.Contains(check.constraint.Groups(), group) {
			labels = append(labels, check.label)
		}
	}
	return labels
}

func TestGroupSelection(t *testing.T) {
	checks := []labelled{
		{label: "name", constraint: validator.Length[string]("name", 1, 64)},
		{label: "email", constraint: validator.Length[string]("email", 3, 254).In("create")},
		{label: "password", constraint: validator.Length[string]("password", 12, 128).In("create", "update")},
	}

	cases := []struct {
		group string
		want  []string
	}{
		{validator.DefaultGroup, []string{"name"}},
		{"create", []string{"email", "password"}},
		{"update", []string{"password"}},
		{"delete", nil},
	}
	for _, test := range cases {
		if got := selected(test.group, checks); !slices.Equal(got, test.want) {
			t.Errorf("group %q selected %v, want %v", test.group, got, test.want)
		}
	}

	// Naming no group puts a constraint back in the default group rather than in
	// no group at all.
	if got := checks[1].constraint.In().Groups(); !slices.Equal(got, []string{validator.DefaultGroup}) {
		t.Fatalf("In() groups = %v, want [%s]", got, validator.DefaultGroup)
	}

	// Groups is a copy: a caller cannot mutate the constraint through it.
	groups := checks[2].constraint.Groups()
	groups[0] = "mutated"
	if got := checks[2].constraint.Groups(); !slices.Equal(got, []string{"create", "update"}) {
		t.Fatalf("Groups() = %v after mutating a returned slice, want [create update]", got)
	}

	// Group order is the order the caller named, not a map's or a sort's.
	if got := validator.Length[string]("name", 1, 2).In("b", "a").Groups(); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("In(b, a).Groups() = %v, want [b a]", got)
	}
}

// --- Built-in rules ------------------------------------------------------

func TestLength(t *testing.T) {
	name := validator.Length[string]("name", 3, 5)
	for value, want := range map[string]int{"abc": 0, "abcde": 0, "ab": 1, "abcdef": 1} {
		if got := len(name.Check(validator.Present(value))); got != want {
			t.Errorf("Length.Check(%q) returned %d violations, want %d", value, got, want)
		}
	}

	// Length counts Unicode code points, the same unit as JSON Schema's
	// minLength and maxLength, so two two-byte characters are length two.
	runes := validator.Length[string]("name", 2, 2)
	if got := runes.Check(validator.Present("éé")); len(got) != 0 {
		t.Fatalf("Length.Check(éé) = %v, want no violations", got)
	}
	if got := runes.Check(validator.Present("ééé")); len(got) != 1 {
		t.Fatalf("Length.Check(ééé) = %v, want one violation", got)
	}

	if err := validator.Length[string]("name", -1, 5).Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Length(-1, 5).Validate() = %v, want ErrInvalid", err)
	}
	if err := validator.Length[string]("name", 5, 2).Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Length(5, 2).Validate() = %v, want ErrInvalid", err)
	}
	if err := name.Validate(); err != nil {
		t.Fatalf("Length(3, 5).Validate() = %v, want nil", err)
	}
}

func TestRange(t *testing.T) {
	age := validator.Range[int]("age", 18, 120)
	for value, want := range map[int]int{18: 0, 120: 0, 17: 1, 121: 1} {
		if got := len(age.Check(validator.Present(value))); got != want {
			t.Errorf("Range.Check(%d) returned %d violations, want %d", value, got, want)
		}
	}

	ratio := validator.Range[float64]("ratio", 0.5, 1.5)
	if got := ratio.Check(validator.Present(0.5)); len(got) != 0 {
		t.Fatalf("Range.Check(0.5) = %v, want no violations", got)
	}
	if got := ratio.Check(validator.Present(1.6)); len(got) != 1 {
		t.Fatalf("Range.Check(1.6) = %v, want one violation", got)
	}

	// cmp.Ordered also covers strings: an ordered comparison is a valid runtime
	// rule even though JSON Schema cannot express it.
	lexical := validator.Range[string]("code", "aaa", "mmm")
	if got := lexical.Check(validator.Present("bbb")); len(got) != 0 {
		t.Fatalf("Range.Check(bbb) = %v, want no violations", got)
	}
	if got := lexical.Check(validator.Present("zzz")); len(got) != 1 {
		t.Fatalf("Range.Check(zzz) = %v, want one violation", got)
	}

	if err := validator.Range[int]("age", 120, 18).Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Range(120, 18).Validate() = %v, want ErrInvalid", err)
	}
	if err := age.Validate(); err != nil {
		t.Fatalf("Range(18, 120).Validate() = %v, want nil", err)
	}
}

func TestPattern(t *testing.T) {
	pattern, err := validator.Pattern("sku", `^[A-Z]{3}-\d{4}$`)
	if err != nil {
		t.Fatalf("Pattern() error = %v, want nil", err)
	}
	if got := pattern.Check(validator.Present("ABC-1234")); len(got) != 0 {
		t.Fatalf("Pattern.Check(ABC-1234) = %v, want no violations", got)
	}
	if got := pattern.Check(validator.Present("abc-1234")); len(got) != 1 {
		t.Fatalf("Pattern.Check(abc-1234) = %v, want one violation", got)
	}

	if _, err := validator.Pattern("sku", `[`); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Pattern([) error = %v, want ErrInvalid", err)
	}
	if err := pattern.Validate(); err != nil {
		t.Fatalf("compiled pattern.Validate() = %v, want nil", err)
	}
}

func TestEnum(t *testing.T) {
	state := validator.Enum[string]("state", "pending", "active", "closed")
	for value, want := range map[string]int{"pending": 0, "closed": 0, "deleted": 1} {
		if got := len(state.Check(validator.Present(value))); got != want {
			t.Errorf("Enum.Check(%q) returned %d violations, want %d", value, got, want)
		}
	}

	if err := validator.Enum[string]("state").Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Enum().Validate() = %v, want ErrInvalid", err)
	}
	if err := state.Validate(); err != nil {
		t.Fatalf("Enum(pending, active, closed).Validate() = %v, want nil", err)
	}
}

func TestCustomRule(t *testing.T) {
	even := validator.New("count", "even", func(value int) error {
		if value%2 != 0 {
			return errors.New("value is odd")
		}
		return nil
	})
	if got := even.Check(validator.Present(4)); len(got) != 0 {
		t.Fatalf("custom.Check(4) = %v, want no violations", got)
	}
	got := requireOne(t, even.Check(validator.Present(3)))
	if got.Rule != "even" || got.Message != validator.MessageCustom || got.Detail != "value is odd" {
		t.Fatalf("custom.Check(3) = %+v, want rule even with %s and the rule's detail", got, validator.MessageCustom)
	}
}

func TestWithMessage(t *testing.T) {
	const key = validator.MessageKey("acme.name_too_short")
	length := validator.Length[string]("name", 3, 64).WithMessage(key)
	got := requireOne(t, length.Check(validator.Present("ab")))
	if got.Message != key {
		t.Fatalf("WithMessage violation = %+v, want message %q", got, key)
	}
	if err := length.Validate(); err != nil {
		t.Fatalf("WithMessage(...).Validate() = %v, want nil", err)
	}

	empty := validator.Length[string]("name", 3, 64).WithMessage("")
	if err := empty.Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf(`WithMessage("").Validate() = %v, want ErrInvalid`, err)
	}
}

// --- Construction --------------------------------------------------------

func TestConstraintValidateRejectsMalformed(t *testing.T) {
	var zero validator.Constraint[string]
	tests := map[string]func() error{
		"zero value":            zero.Validate,
		"empty name":            validator.New("name", "", func(string) error { return nil }).Validate,
		"malformed path":        validator.New("bad path", "custom", func(string) error { return nil }).Validate,
		"empty group name":      validator.Length[string]("name", 1, 5).In("").Validate,
		"duplicate group":       validator.Length[string]("name", 1, 5).In("create", "create").Validate,
		"empty message key":     validator.Length[string]("name", 1, 5).WithMessage("").Validate,
		"length inverted":       validator.Length[string]("name", 5, 2).Validate,
		"length negative bound": validator.Length[string]("name", -1, 2).Validate,
		"range inverted":        validator.Range[int]("age", 120, 18).Validate,
		"enum without values":   validator.Enum[string]("state").Validate,
	}
	for name, validate := range tests {
		if err := validate(); !errors.Is(err, validator.ErrInvalid) {
			t.Errorf("%s.Validate() = %v, want ErrInvalid", name, err)
		}
	}
}

func TestConstraintValidateAcceptsWellFormed(t *testing.T) {
	pattern, err := validator.Pattern("sku", `^[A-Z]+$`)
	if err != nil {
		t.Fatalf("Pattern() error = %v", err)
	}
	tests := map[string]func() error{
		"required": validator.Required[string]("name").Validate,
		"length":   validator.Length[string]("name", 1, 64).Validate,
		"range":    validator.Range[string]("code", "aaa", "zzz").Validate,
		"pattern":  pattern.Validate,
		"enum":     validator.Enum[string]("state", "on", "off").Validate,
		"custom":   validator.New("name", "custom", func(string) error { return nil }).Validate,
		"grouped":  validator.Length[string]("name", 1, 64).In("create", "update").Validate,
		"message":  validator.Length[string]("name", 1, 64).WithMessage("acme.name").Validate,
	}
	for name, validate := range tests {
		if err := validate(); err != nil {
			t.Errorf("%s.Validate() = %v, want nil", name, err)
		}
	}
}

// --- Field paths ---------------------------------------------------------

func TestParsePath(t *testing.T) {
	valid := []string{"", "name", "user.addresses", "user.addresses[0].city", "items[0]", "_x", "a1.b2", "matrix[0][1]"}
	for _, input := range valid {
		path, err := validator.ParsePath(input)
		if err != nil {
			t.Errorf("ParsePath(%q) error = %v, want nil", input, err)
			continue
		}
		if string(path) != input {
			t.Errorf("ParsePath(%q) = %q, want the same path", input, path)
		}
	}

	invalid := []string{"user..city", "1abc", "a[-1]", "a[0", "a[x]", "a b", "a.", ".a", "[0]", "a[0]x"}
	for _, input := range invalid {
		if _, err := validator.ParsePath(input); !errors.Is(err, validator.ErrInvalid) {
			t.Errorf("ParsePath(%q) error = %v, want ErrInvalid", input, err)
		}
	}
}

func TestFieldPathRendering(t *testing.T) {
	if got := validator.RootPath().String(); got != "." {
		t.Fatalf("RootPath().String() = %q, want %q", got, ".")
	}
	if !validator.RootPath().IsRoot() {
		t.Fatal("RootPath().IsRoot() = false, want true")
	}

	path := validator.RootPath().Child("user").Child("addresses").Index(0).Child("city")
	if got, want := string(path), "user.addresses[0].city"; got != want {
		t.Fatalf("built path = %q, want %q", got, want)
	}
	if err := path.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}

	// Child and Index are total: they append without validating.
	if err := validator.RootPath().Child("not a name").Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Child(not a name).Validate() = %v, want ErrInvalid", err)
	}
	if err := validator.RootPath().Index(-1).Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Index(-1).Validate() = %v, want ErrInvalid", err)
	}
}

func TestFieldPathParent(t *testing.T) {
	cases := []struct {
		path   validator.FieldPath
		parent validator.FieldPath
		ok     bool
	}{
		{"items[0]", "items", true},
		{"items[0].sku", "items[0]", true},
		{"items[0][1]", "items[0]", true},
		{"user.addresses", "user", true},
		{"name", "", true},
		{"", "", false},
	}
	for _, test := range cases {
		parent, ok := test.path.Parent()
		if ok != test.ok || parent != test.parent {
			t.Errorf("%q.Parent() = (%q, %t), want (%q, %t)", test.path, parent, ok, test.parent, test.ok)
		}
	}
}

// --- Presence values -----------------------------------------------------

func TestPresenceStringAndValidate(t *testing.T) {
	cases := map[validator.Presence]string{
		validator.PresenceUnspecified: "unspecified",
		validator.PresenceAbsent:      "absent",
		validator.PresenceNull:        "null",
		validator.PresencePresent:     "present",
		validator.Presence(9):         "unknown(9)",
	}
	for presence, want := range cases {
		if got := presence.String(); got != want {
			t.Errorf("Presence(%d).String() = %q, want %q", presence, got, want)
		}
	}

	for _, presence := range []validator.Presence{
		validator.PresenceAbsent,
		validator.PresenceNull,
		validator.PresencePresent,
	} {
		if err := presence.Validate(); err != nil {
			t.Errorf("Presence(%s).Validate() = %v, want nil", presence, err)
		}
	}
	for _, presence := range []validator.Presence{validator.PresenceUnspecified, validator.Presence(9)} {
		if err := presence.Validate(); !errors.Is(err, validator.ErrInvalid) {
			t.Errorf("Presence(%s).Validate() = %v, want ErrInvalid", presence, err)
		}
	}
}

// --- Violation rendering and purity --------------------------------------

func TestViolationErrorNeverRendersTheValue(t *testing.T) {
	const secret = "hunter2"
	got := requireOne(t, validator.Length[string]("password", 12, 128).Check(validator.Present(secret)))
	line := got.Error()
	if line == "" || strings.Contains(line, secret) {
		t.Fatalf("Violation.Error() = %q, want a line without the value", line)
	}
	if got.Detail == "" {
		t.Fatal("Violation.Detail is empty, want the rule's own text")
	}
}

func TestValidationIsRepeatable(t *testing.T) {
	// Validation reads no clock, network or global state: the same input twice
	// produces identical violations. The suite runs with no network access and
	// still passes.
	name := validator.Length[string]("name", 3, 64).In("create")
	first := name.Check(validator.Present("ab"))
	second := name.Check(validator.Present("ab"))
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated Check = %v then %v, want identical violations", first, second)
	}

	for i := range 100 {
		if got := name.Check(validator.Present("abc")); len(got) != 0 {
			t.Fatalf("Check on iteration %d = %v, want no violations", i, got)
		}
	}
}

func TestConcurrentCheck(t *testing.T) {
	state := validator.Enum[string]("state", "pending", "active").In("create", "update")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				if got := state.Check(validator.Present("active")); len(got) != 0 {
					t.Errorf("concurrent Check = %v, want no violations", got)
					return
				}
				if got := state.Check(validator.Present("deleted")); len(got) != 1 {
					t.Errorf("concurrent Check = %v, want one violation", got)
					return
				}
			}
		})
	}
	wg.Wait()
}

// --- Helpers -------------------------------------------------------------

// requireOne asserts exactly one violation and returns it.
func requireOne(t *testing.T, got validator.Violations) validator.Violation {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %d violations (%v), want exactly one", len(got), got)
	}
	return got[0]
}
