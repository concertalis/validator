package validator_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/concertalis/validator"
)

// --- Golden output -------------------------------------------------------

// metadataFixtures returns the metadata the golden file pins: every built-in
// rule, grouped and keyed constraints, and a custom rule.
func metadataFixtures() []validator.Metadata {
	pattern, err := validator.Pattern("user.email", `^[^@]+@[^@]+\.[^@]+$`)
	if err != nil {
		panic(err)
	}
	return []validator.Metadata{
		validator.Required[string]("name").Metadata(),
		validator.Length[string]("user.name", 3, 64).Metadata(),
		validator.Length[string]("user.bio", 0, 280).In("create", "update").Metadata(),
		validator.Range[int]("profile.age", 18, 120).Metadata(),
		validator.Range[float64]("ratio", 0.5, 1.5).Metadata(),
		validator.Range[string]("code", "aaa", "zzz").Metadata(),
		pattern.Metadata(),
		validator.Enum[string]("state", "pending", "active", "closed").Metadata(),
		validator.Length[string]("nickname", 1, 32).WithMessage("acme.nickname_length").Metadata(),
		validator.New("count", "even", func(int) error { return nil }).Metadata(),
	}
}

// renderMetadata renders metadata in a fixed, locale-independent text form. It
// is a test concern, not part of the public API; the golden file pins bytes so a
// reordering or a formatting change fails loudly.
func renderMetadata(entries []validator.Metadata) string {
	var lines []string
	for i, meta := range entries {
		lines = append(lines,
			fmt.Sprintf("constraint %d", i),
			"  rule: "+meta.Rule,
			"  message: "+string(meta.Message),
			fmt.Sprintf("  runtime_only: %t", meta.RuntimeOnly()),
			"  paths: "+joinFieldPaths(meta.Paths),
			"  groups: "+strings.Join(meta.Groups, ","),
			"  keywords: "+joinOrDash(meta.SchemaKeywords),
			"  params: "+joinParams(meta.Params),
		)
	}
	return strings.Join(lines, "\n") + "\n"
}

func TestMetadataGolden(t *testing.T) {
	entries := metadataFixtures()
	got := renderMetadata(entries)
	if again := renderMetadata(entries); again != got {
		t.Fatalf("rendering the same metadata twice differed:\n--- first ---\n%s\n--- second ---\n%s", got, again)
	}

	path := filepath.Join("testdata", "metadata", "builtin.golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create golden directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden file: %v", err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden file: %v (run with UPDATE_GOLDEN=1 to create it)", err)
	}
	if string(want) != got {
		t.Errorf("metadata output does not match %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

func TestMetadataIsByteStable(t *testing.T) {
	first := renderMetadata(metadataFixtures())
	for i := range 50 {
		if got := renderMetadata(metadataFixtures()); got != first {
			t.Fatalf("metadata rendering %d differed from the first", i)
		}
	}
}

// --- Runtime-only --------------------------------------------------------

func TestCustomRuleIsRuntimeOnly(t *testing.T) {
	custom := validator.New("count", "even", func(value int) error {
		if value%2 != 0 {
			return errors.New("value is odd")
		}
		return nil
	})
	meta := custom.Metadata()
	if !meta.RuntimeOnly() {
		t.Fatalf("custom rule.RuntimeOnly() = false, want true")
	}
	if len(meta.SchemaKeywords) != 0 {
		t.Fatalf("custom rule keywords = %v, want none", meta.SchemaKeywords)
	}
	if meta.Rule != "even" || meta.Message != validator.MessageCustom {
		t.Fatalf("custom metadata = %+v, want rule even with %s", meta, validator.MessageCustom)
	}

	// Renaming the message key does not make the rule generatable.
	keyed := custom.WithMessage("acme.even").Metadata()
	if !keyed.RuntimeOnly() || keyed.Message != "acme.even" {
		t.Fatalf("keyed custom metadata = %+v, want runtime-only with the custom key", keyed)
	}
}

func TestBuiltinMetadataIsEnforceable(t *testing.T) {
	pattern, err := validator.Pattern("sku", `^[A-Z]+$`)
	if err != nil {
		t.Fatalf("Pattern() error = %v", err)
	}

	checks := map[string]validator.Metadata{
		"validator.required":  validator.Required[string]("name").Metadata(),
		"validator.length":    validator.Length[string]("name", 1, 64).Metadata(),
		"validator.range int": validator.Range[int]("age", 18, 120).Metadata(),
		"validator.pattern":   pattern.Metadata(),
		"validator.enum":      validator.Enum[string]("state", "on", "off").Metadata(),
	}
	for name, meta := range checks {
		if meta.RuntimeOnly() {
			t.Errorf("%s.RuntimeOnly() = true, want false", name)
		}
		if len(meta.SchemaKeywords) == 0 {
			t.Errorf("%s has no schema keywords, want at least one", name)
		}
		if err := meta.Validate(); err != nil {
			t.Errorf("%s.Validate() = %v, want nil", name, err)
		}
	}

	// A string range is a valid ordered rule, but minimum and maximum do not
	// apply to strings, so no schema can enforce it.
	lexical := validator.Range[string]("code", "aaa", "zzz").Metadata()
	if !lexical.RuntimeOnly() || len(lexical.SchemaKeywords) != 0 {
		t.Fatalf("Range[string] metadata = %+v, want runtime-only with no keywords", lexical)
	}
	if err := lexical.Validate(); err != nil {
		t.Fatalf("Range[string].Validate() = %v, want nil", err)
	}
}

func TestMessageKeyPerBuiltin(t *testing.T) {
	pattern, err := validator.Pattern("sku", `^[A-Z]+$`)
	if err != nil {
		t.Fatalf("Pattern() error = %v", err)
	}
	cases := map[validator.MessageKey]validator.Metadata{
		validator.MessageRequired: validator.Required[string]("name").Metadata(),
		validator.MessageLength:   validator.Length[string]("name", 1, 64).Metadata(),
		validator.MessageRange:    validator.Range[int]("age", 18, 120).Metadata(),
		validator.MessagePattern:  pattern.Metadata(),
		validator.MessageEnum:     validator.Enum[string]("state", "on", "off").Metadata(),
	}
	for key, meta := range cases {
		if meta.Message != key {
			t.Errorf("rule %q message = %q, want %q", meta.Rule, meta.Message, key)
		}
	}
}

// --- Metadata validation -------------------------------------------------

func TestMetadataValidateRejectsMalformed(t *testing.T) {
	base := func() validator.Metadata {
		return validator.Length[string]("name", 1, 5).Metadata()
	}
	tests := map[string]validator.Metadata{
		"empty rule": func() validator.Metadata {
			meta := base()
			meta.Rule = ""
			return meta
		}(),
		"empty message": func() validator.Metadata {
			meta := base()
			meta.Message = ""
			return meta
		}(),
		"no paths": func() validator.Metadata {
			meta := base()
			meta.Paths = nil
			return meta
		}(),
		"malformed path": func() validator.Metadata {
			meta := base()
			meta.Paths = []validator.FieldPath{"bad path"}
			return meta
		}(),
		"no groups": func() validator.Metadata {
			meta := base()
			meta.Groups = nil
			return meta
		}(),
		"duplicate group": func() validator.Metadata {
			meta := base()
			meta.Groups = []string{"create", "create"}
			return meta
		}(),
		"length without params": func() validator.Metadata {
			meta := base()
			meta.Params = nil
			return meta
		}(),
		"length inverted params": func() validator.Metadata {
			meta := base()
			meta.Params = validator.Params{{Name: "min", Value: "5"}, {Name: "max", Value: "2"}}
			return meta
		}(),
		"length negative param": func() validator.Metadata {
			meta := base()
			meta.Params = validator.Params{{Name: "min", Value: "-1"}, {Name: "max", Value: "2"}}
			return meta
		}(),
		"range without params": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"age"},
				Rule:    "range",
				Message: validator.MessageRange,
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
		"range inverted params": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"age"},
				Rule:    "range",
				Message: validator.MessageRange,
				Params:  validator.Params{{Name: "min", Value: "120"}, {Name: "max", Value: "18"}},
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
		"pattern without pattern": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"sku"},
				Rule:    "pattern",
				Message: validator.MessagePattern,
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
		"pattern malformed": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"sku"},
				Rule:    "pattern",
				Message: validator.MessagePattern,
				Params:  validator.Params{{Name: "pattern", Value: "["}},
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
		"enum without values": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"state"},
				Rule:    "enum",
				Message: validator.MessageEnum,
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
		"required with params": func() validator.Metadata {
			return validator.Metadata{
				Paths:   []validator.FieldPath{"name"},
				Rule:    "required",
				Message: validator.MessageRequired,
				Params:  validator.Params{{Name: "unexpected", Value: "1"}},
				Groups:  []string{validator.DefaultGroup},
			}
		}(),
	}
	for name, meta := range tests {
		if err := meta.Validate(); !errors.Is(err, validator.ErrInvalid) {
			t.Errorf("%s.Validate() = %v, want ErrInvalid", name, err)
		}
	}
}

func TestMetadataValidateAcceptsMalformedFreeMetadata(t *testing.T) {
	for i, meta := range metadataFixtures() {
		if err := meta.Validate(); err != nil {
			t.Errorf("fixture %d (%s).Validate() = %v, want nil", i, meta.Rule, err)
		}
	}
}

// --- Derivation and copying ----------------------------------------------

func TestMetadataIsDerivedFromTheConstraint(t *testing.T) {
	length := validator.Length[string]("name", 1, 64).In("create", "update").WithMessage("acme.name")
	meta := length.Metadata()

	if meta.Rule != "length" || !reflect.DeepEqual(meta.Paths, []validator.FieldPath{"name"}) {
		t.Fatalf("metadata = %+v, want rule length on path name", meta)
	}
	if !reflect.DeepEqual(meta.Groups, []string{"create", "update"}) {
		t.Fatalf("metadata groups = %v, want [create update]", meta.Groups)
	}
	if meta.Message != "acme.name" {
		t.Fatalf("metadata message = %q, want acme.name", meta.Message)
	}
	minParam, ok := meta.Params.Get("min")
	if !ok || minParam.Value != "1" {
		t.Fatalf("metadata min param = %+v, %t, want 1", minParam, ok)
	}
	if _, ok := meta.Params.Get("missing"); ok {
		t.Fatal("Params.Get(missing) reported a parameter")
	}

	// Metadata is a copy: mutating it cannot change the constraint.
	meta.Params[0].Value = "999"
	meta.Groups[0] = "mutated"
	meta.Paths[0] = "mutated"
	again := length.Metadata()
	if again.Params[0].Value != "1" || again.Groups[0] != "create" || again.Paths[0] != "name" {
		t.Fatalf("constraint changed through its metadata: %+v", again)
	}
}

// --- Helpers -------------------------------------------------------------

// joinFieldPaths renders paths with "." for the root.
func joinFieldPaths(paths []validator.FieldPath) string {
	rendered := make([]string, len(paths))
	for i, path := range paths {
		rendered[i] = path.String()
	}
	return joinOrDash(rendered)
}

// joinParams renders parameters in their constructor order, or "-" for none.
func joinParams(params validator.Params) string {
	if len(params) == 0 {
		return "-"
	}
	rendered := make([]string, len(params))
	for i, param := range params {
		rendered[i] = param.Name + "=" + param.Value
	}
	return strings.Join(rendered, " ")
}

// joinOrDash joins values with a comma, or renders "-" when there are none.
func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ",")
}
