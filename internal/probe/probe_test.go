package probe_test

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/concertalis/validator/internal/probe"
)

// createUser is the value every binding test reads from.
type createUser struct {
	Name      string
	Email     string
	Role      string
	StartDate string
	EndDate   string
	Age       int
}

func TestPresence(t *testing.T) {
	t.Parallel()

	cases := map[probe.Presence]string{
		probe.PresenceAbsent:  "absent",
		probe.PresenceNull:    "null",
		probe.PresencePresent: "present",
	}
	for presence, want := range cases {
		if got := presence.String(); got != want {
			t.Fatalf("Presence(%d).String() = %q, want %q", presence, got, want)
		}
		if err := presence.Validate(); err != nil {
			t.Fatalf("Presence(%d).Validate() = %v, want nil", presence, err)
		}
	}

	if got := probe.Presence(0).String(); got != "unspecified" {
		t.Fatalf("Presence(0).String() = %q, want unspecified", got)
	}
	if err := probe.Presence(0).Validate(); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("Presence(0).Validate() = %v, want ErrInvalid", err)
	}
}

func TestFieldPath(t *testing.T) {
	t.Parallel()

	root := probe.RootPath()
	if !root.IsRoot() {
		t.Fatal("RootPath().IsRoot() = false, want true")
	}
	if got := root.String(); got != "." {
		t.Fatalf("RootPath().String() = %q, want %q", got, ".")
	}

	user := root.Child("user")
	if got := user.String(); got != "user" {
		t.Fatalf("RootPath().Child(%q) = %q", "user", got)
	}
	first := user.Child("items").Index(0)
	if got := first.String(); got != "user.items[0]" {
		t.Fatalf("chained path = %q, want %q", got, "user.items[0]")
	}
	city := first.Child("city")
	if got := city.String(); got != "user.items[0].city" {
		t.Fatalf("chained path = %q, want %q", got, "user.items[0].city")
	}

	parent, ok := city.Parent()
	if !ok || parent.String() != "user.items[0]" {
		t.Fatalf("city.Parent() = %q, %v", parent, ok)
	}
	parent, ok = first.Parent()
	if !ok || parent.String() != "user.items" {
		t.Fatalf("indexed.Parent() = %q, %v", parent, ok)
	}
	parent, ok = user.Parent()
	if !ok || !parent.IsRoot() {
		t.Fatalf("top-level.Parent() = %q, %v, want root", parent, ok)
	}
	if _, ok = root.Parent(); ok {
		t.Fatal("RootPath().Parent() reported a parent")
	}

	for _, valid := range []string{"", "user", "user.name", "items[0]", "items[0].sku", "a_b9.c"} {
		path, err := probe.ParsePath(valid)
		if err != nil {
			t.Fatalf("ParsePath(%q) = %v", valid, err)
		}
		if err := path.Validate(); err != nil {
			t.Fatalf("%q.Validate() = %v", valid, err)
		}
	}

	for _, invalid := range []string{"user.", ".user", "0user", "user..name", "items[", "items[-1]", "items[x]", "items[0", "us er"} {
		if _, err := probe.ParsePath(invalid); !errors.Is(err, probe.ErrInvalid) {
			t.Fatalf("ParsePath(%q) = %v, want ErrInvalid", invalid, err)
		}
	}

	raw := probe.FieldPath("9bad")
	if err := raw.Validate(); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("FieldPath.Validate() = %v, want ErrInvalid", err)
	}
	if got := raw.String(); got != "9bad" {
		t.Fatalf("FieldPath.String() = %q, want %q", got, "9bad")
	}
}

func TestFieldAndRule(t *testing.T) {
	t.Parallel()

	present := probe.Present("")
	if present.IsAbsent() {
		t.Fatal("Present(\"\").IsAbsent() = true, want false")
	}
	if present.Presence != probe.PresencePresent || present.Value != "" {
		t.Fatalf("Present(\"\") = %+v", present)
	}

	absent := probe.Absent[string]()
	if !absent.IsAbsent() {
		t.Fatal("Absent().IsAbsent() = false, want true")
	}
	null := probe.Null[string]()
	if null.IsAbsent() {
		t.Fatal("Null().IsAbsent() = true, want false")
	}

	var rule probe.Rule[string] = func(value string) error {
		if value == "bad" {
			return errors.New("bad value")
		}
		return nil
	}
	if err := rule("good"); err != nil {
		t.Fatalf("rule(good) = %v", err)
	}
	if err := rule("bad"); err == nil {
		t.Fatal("rule(bad) = nil, want an error")
	}
}

func TestMessageKeys(t *testing.T) {
	t.Parallel()

	keys := []probe.MessageKey{
		probe.MessageRequired,
		probe.MessageLength,
		probe.MessageRange,
		probe.MessagePattern,
		probe.MessageEnum,
		probe.MessageCustom,
		probe.MessageCrossField,
		probe.MessagePresence,
	}
	seen := make(map[probe.MessageKey]bool, len(keys))
	for _, key := range keys {
		if key == "" {
			t.Fatal("empty message key")
		}
		if !strings.HasPrefix(string(key), "validator.") {
			t.Fatalf("message key %q does not start with validator.", key)
		}
		if seen[key] {
			t.Fatalf("duplicate message key %q", key)
		}
		seen[key] = true
	}
}

func TestParams(t *testing.T) {
	t.Parallel()

	params := probe.Params{{Name: "min", Value: "3"}, {Name: "value", Value: "a"}, {Name: "value", Value: "b"}}
	param, ok := params.Get("min")
	if !ok || param.Value != "3" {
		t.Fatalf("Get(min) = %+v, %v", param, ok)
	}
	if _, ok := params.Get("max"); ok {
		t.Fatal("Get(max) reported a parameter")
	}
}

func TestMetadata(t *testing.T) {
	t.Parallel()

	length := probe.Length[string]("name", 3, 64).Metadata()
	if length.Rule != "length" || length.Message != probe.MessageLength {
		t.Fatalf("length metadata = %+v", length)
	}
	if length.RuntimeOnly() {
		t.Fatal("length metadata is runtime-only, want enforceable")
	}
	if len(length.SchemaKeywords) != 2 || len(length.Paths) != 1 || length.Groups[0] != probe.DefaultGroup {
		t.Fatalf("length metadata = %+v", length)
	}
	if err := length.Validate(); err != nil {
		t.Fatalf("length.Validate() = %v", err)
	}

	custom := probe.New[string]("name", "starts_with_a", func(string) error { return nil }).Metadata()
	if !custom.RuntimeOnly() {
		t.Fatal("custom metadata is not runtime-only")
	}

	invalid := []probe.Metadata{
		{Message: probe.MessageCustom, Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}},
		{Rule: "custom", Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}},
		{Rule: "custom", Message: probe.MessageCustom, Groups: []string{probe.DefaultGroup}},
		{Rule: "custom", Message: probe.MessageCustom, Paths: []probe.FieldPath{"9bad"}, Groups: []string{probe.DefaultGroup}},
		{Rule: "custom", Message: probe.MessageCustom, Paths: []probe.FieldPath{"name"}, Groups: []string{""}},
		{Rule: "custom", Message: probe.MessageCustom, Paths: []probe.FieldPath{"name"}, Groups: []string{"a", "a"}},
		{Rule: "required", Message: probe.MessageRequired, Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}, Params: probe.Params{{Name: "x", Value: "1"}}},
		{Rule: "length", Message: probe.MessageLength, Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}, Params: probe.Params{{Name: "min", Value: "9"}, {Name: "max", Value: "3"}}},
		{Rule: "range", Message: probe.MessageRange, Paths: []probe.FieldPath{"age"}, Groups: []string{probe.DefaultGroup}, Params: probe.Params{{Name: "min", Value: "9"}, {Name: "max", Value: "3"}}},
		{Rule: "pattern", Message: probe.MessagePattern, Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}},
		{Rule: "enum", Message: probe.MessageEnum, Paths: []probe.FieldPath{"role"}, Groups: []string{probe.DefaultGroup}},
	}
	for i, metadata := range invalid {
		if err := metadata.Validate(); !errors.Is(err, probe.ErrInvalid) {
			t.Fatalf("invalid metadata %d.Validate() = %v, want ErrInvalid", i, err)
		}
	}

	lexicographic := probe.Range[string]("name", "a", "z").Metadata()
	if err := lexicographic.Validate(); err != nil {
		t.Fatalf("lexicographic range.Validate() = %v", err)
	}
}

func TestConstraintBuiltins(t *testing.T) {
	t.Parallel()

	name := probe.RootPath().Child("name")
	age := probe.RootPath().Child("age")
	role := probe.RootPath().Child("role")

	required := probe.Required[string](name)
	if got := required.Paths(); len(got) != 1 || got[0] != name {
		t.Fatalf("Required.Paths() = %v", got)
	}
	if got := required.Groups(); len(got) != 1 || got[0] != probe.DefaultGroup {
		t.Fatalf("Required.Groups() = %v", got)
	}
	if err := required.Validate(); err != nil {
		t.Fatalf("Required.Validate() = %v", err)
	}
	if got := required.Check(probe.Absent[string]()); len(got) != 1 || got[0].Rule != "required" {
		t.Fatalf("Required.Check(absent) = %v", got)
	}
	if got := required.Check(probe.Null[string]()); len(got) != 1 {
		t.Fatalf("Required.Check(null) = %v, want one violation", got)
	}
	if got := required.Check(probe.Present("")); len(got) != 0 {
		t.Fatalf("Required.Check(present zero) = %v, want none", got)
	}
	if got := required.WithMessage(probe.MessageCustom).Metadata().Message; got != probe.MessageCustom {
		t.Fatalf("WithMessage = %q", got)
	}

	length := probe.Length[string](name, 3, 5)
	if got := length.Check(probe.Present("ab")); len(got) != 1 || got[0].Message != probe.MessageLength {
		t.Fatalf("Length.Check(ab) = %v", got)
	}
	if got := length.Check(probe.Present("abcd")); len(got) != 0 {
		t.Fatalf("Length.Check(abcd) = %v", got)
	}
	if got := length.Check(probe.Absent[string]()); len(got) != 0 {
		t.Fatalf("Length.Check(absent) = %v, want none", got)
	}

	ageRange := probe.Range[int](age, 18, 120)
	if got := ageRange.Check(probe.Present(0)); len(got) != 1 {
		t.Fatalf("Range.Check(present zero) = %v, want one violation", got)
	}
	if got := ageRange.Check(probe.Absent[int]()); len(got) != 0 {
		t.Fatalf("Range.Check(absent) = %v, want none", got)
	}
	if got := ageRange.Check(probe.Present(30)); len(got) != 0 {
		t.Fatalf("Range.Check(30) = %v", got)
	}
	if err := ageRange.Validate(); err != nil {
		t.Fatalf("Range.Validate() = %v", err)
	}

	if _, err := probe.Pattern(name, "["); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("Pattern(\"[\") = %v, want ErrInvalid", err)
	}
	pattern, err := probe.Pattern(name, "^[a-z]+$")
	if err != nil {
		t.Fatalf("Pattern = %v", err)
	}
	if got := pattern.Check(probe.Present("AB")); len(got) != 1 {
		t.Fatalf("Pattern.Check(AB) = %v", got)
	}
	if got := pattern.Check(probe.Present("andrea")); len(got) != 0 {
		t.Fatalf("Pattern.Check(andrea) = %v", got)
	}
	if err := pattern.Validate(); err != nil {
		t.Fatalf("Pattern.Validate() = %v", err)
	}
	if got := pattern.Groups(); len(got) != 1 {
		t.Fatalf("Pattern.Groups() = %v", got)
	}

	enum := probe.Enum[string](role, "admin", "member")
	if got := enum.Check(probe.Present("guest")); len(got) != 1 || got[0].Message != probe.MessageEnum {
		t.Fatalf("Enum.Check(guest) = %v", got)
	}
	if got := enum.Check(probe.Present("admin")); len(got) != 0 {
		t.Fatalf("Enum.Check(admin) = %v", got)
	}
	if err := enum.Validate(); err != nil {
		t.Fatalf("Enum.Validate() = %v", err)
	}

	unnamed := probe.Constraint[string]{}
	if err := unnamed.Validate(); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("zero Constraint.Validate() = %v, want ErrInvalid", err)
	}

	unspecified := probe.Required[string](name).Check(probe.Field[string]{Value: "x"})
	if len(unspecified) != 1 || unspecified[0].Rule != "presence" || unspecified[0].Message != probe.MessagePresence {
		t.Fatalf("Check(unspecified presence) = %v", unspecified)
	}
}

func TestConstraintGroups(t *testing.T) {
	t.Parallel()

	constraint := probe.Length[string]("name", 1, 5).In("create", "update")
	if got := constraint.Groups(); len(got) != 2 || got[0] != "create" || got[1] != "update" {
		t.Fatalf("In(create, update).Groups() = %v", got)
	}
	if got := constraint.In().Groups(); len(got) != 1 || got[0] != probe.DefaultGroup {
		t.Fatalf("In().Groups() = %v", got)
	}
	if err := constraint.Validate(); err != nil {
		t.Fatalf("grouped constraint.Validate() = %v", err)
	}
}

func TestCrossField(t *testing.T) {
	t.Parallel()

	start := probe.FieldPath("start_date")
	end := probe.FieldPath("end_date")
	rule := probe.NewCross("start_before_end", func(value createUser) error {
		if value.StartDate >= value.EndDate {
			return errors.New("start must precede end")
		}
		return nil
	}).Over(start, end)

	if got := rule.Paths(); len(got) != 2 || got[0] != start || got[1] != end {
		t.Fatalf("CrossField.Paths() = %v", got)
	}
	if got := rule.Groups(); len(got) != 1 || got[0] != probe.DefaultGroup {
		t.Fatalf("CrossField.Groups() = %v", got)
	}
	if err := rule.Validate(); err != nil {
		t.Fatalf("CrossField.Validate() = %v", err)
	}

	violations := rule.Run(createUser{StartDate: "2026-12-02", EndDate: "2026-12-01"})
	if len(violations) != 1 {
		t.Fatalf("Run(invalid) = %v, want one violation", violations)
	}
	if violations[0].Path != start || len(violations[0].Related) != 1 || violations[0].Related[0] != end {
		t.Fatalf("Run(invalid) paths = %+v", violations[0])
	}
	if got := violations[0].Message; got != probe.MessageCrossField {
		t.Fatalf("Run(invalid) message = %q", got)
	}
	if got := rule.Run(createUser{StartDate: "2026-12-01", EndDate: "2026-12-02"}); len(got) != 0 {
		t.Fatalf("Run(valid) = %v", got)
	}

	if got := rule.WithMessage(probe.MessageCustom).Metadata().Message; got != probe.MessageCustom {
		t.Fatalf("CrossField.WithMessage = %q", got)
	}
	if got := rule.In("update").Groups(); len(got) != 1 || got[0] != "update" {
		t.Fatalf("CrossField.In = %v", got)
	}
	if _, ok := rule.Metadata().Params.Get("min"); ok {
		t.Fatal("cross-field metadata has parameters")
	}
	metadata := rule.Metadata()
	if !metadata.RuntimeOnly() {
		t.Fatal("cross-field metadata is not runtime-only")
	}

	rooted := probe.NewCross[string]("non_empty", func(value string) error { return nil })
	if got := rooted.Paths(); len(got) != 1 || !got[0].IsRoot() {
		t.Fatalf("CrossField.Paths() without Over = %v", got)
	}
	if err := rooted.Validate(); err != nil {
		t.Fatalf("rooted.Validate() = %v", err)
	}

	broken := probe.CrossField[string]{}
	if err := broken.Validate(); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("zero CrossField.Validate() = %v, want ErrInvalid", err)
	}
	if got := broken.Run("x"); len(got) != 1 {
		t.Fatalf("zero CrossField.Run() = %v, want one violation", got)
	}
}

func TestBindAndSchema(t *testing.T) {
	t.Parallel()

	schema := probe.NewSchema[createUser]("create_user")
	if got := schema.Name(); got != "create_user" {
		t.Fatalf("Schema.Name() = %q", got)
	}

	nameCheck := probe.Bind(
		probe.Required[string]("name"),
		func(user createUser) probe.Field[string] { return probe.Present(user.Name) },
	)
	if got := nameCheck.Paths(); len(got) != 1 || got[0] != "name" {
		t.Fatalf("Bind.Paths() = %v", got)
	}
	if got := nameCheck.Groups(); len(got) != 1 {
		t.Fatalf("Bind.Groups() = %v", got)
	}
	if err := nameCheck.Validate(); err != nil {
		t.Fatalf("Bind.Validate() = %v", err)
	}
	if got := nameCheck.Run(createUser{Name: ""}); len(got) != 0 {
		t.Fatalf("Bind.Run(present empty) = %v", got)
	}
	if got := nameCheck.Metadata(); got.Rule != "required" {
		t.Fatalf("Bind.Metadata() = %+v", got)
	}

	emailCheck := probe.Bind(
		probe.Length[string]("email", 3, 64).In("create"),
		func(user createUser) probe.Field[string] { return probe.Absent[string]() },
	)
	ageCheck := probe.Bind(
		probe.Range[int]("age", 18, 120),
		func(user createUser) probe.Field[int] {
			if user.Age == 0 {
				return probe.Absent[int]()
			}
			return probe.Present(user.Age)
		},
	)
	dateRule := probe.NewCross("dates", func(value createUser) error {
		if value.StartDate > value.EndDate {
			return errors.New("start after end")
		}
		return nil
	}).Over("start_date", "end_date").In("create")

	if err := schema.Add(nameCheck, emailCheck, ageCheck, dateRule); err != nil {
		t.Fatalf("Schema.Add() = %v", err)
	}

	if got := schema.Validate(createUser{Name: "", Age: 30}); !got.OK() {
		t.Fatalf("Schema.Validate(default) = %v, want OK", got)
	}
	if got := schema.Validate(createUser{Name: "", Age: 10}); got.OK() {
		t.Fatal("Schema.Validate(default) accepted age 10")
	}
	if got := schema.Validate(createUser{StartDate: "b", EndDate: "a"}, "create"); got.OK() {
		t.Fatal("Schema.Validate(create) accepted inverted dates")
	}
	if got := schema.Validate(createUser{StartDate: "b", EndDate: "a"}); !got.OK() {
		t.Fatalf("Schema.Validate(default) ran the create group: %v", got)
	}

	metadata := schema.Metadata()
	if len(metadata) != 4 {
		t.Fatalf("Schema.Metadata() = %d entries, want 4", len(metadata))
	}
	again := schema.Metadata()
	for i := range metadata {
		if metadata[i].Rule != again[i].Rule || metadata[i].Message != again[i].Message {
			t.Fatalf("Schema.Metadata() is not stable at %d", i)
		}
		if len(metadata[i].SchemaKeywords) != len(again[i].SchemaKeywords) {
			t.Fatalf("Schema.Metadata() keywords differ at %d", i)
		}
	}

	if err := schema.Add(nil); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("Schema.Add(nil) = %v, want ErrInvalid", err)
	}
	broken := probe.Bind(
		probe.Constraint[string]{},
		func(user createUser) probe.Field[string] { return probe.Present(user.Name) },
	)
	if err := schema.Add(broken); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("Schema.Add(malformed) = %v, want ErrInvalid", err)
	}
	if got := len(schema.Metadata()); got != 4 {
		t.Fatalf("a refused Add changed the schema: %d entries", got)
	}
}

func TestReport(t *testing.T) {
	t.Parallel()

	empty := probe.Report{}
	if !empty.OK() {
		t.Fatal("empty Report.OK() = false")
	}
	if err := empty.Err(); err != nil {
		t.Fatalf("empty Report.Err() = %v", err)
	}
	if got := empty.Paths(); len(got) != 0 {
		t.Fatalf("empty Report.Paths() = %v", got)
	}

	one := probe.Violation{Path: "name", Rule: "required", Message: probe.MessageRequired, Detail: "secret value"}
	if got := one.Error(); got != "name: required (validator.required)" {
		t.Fatalf("Violation.Error() = %q", got)
	}
	if strings.Contains(one.Error(), "secret") {
		t.Fatal("Violation.Error() rendered Detail")
	}
	if got := (probe.Violations{}).Error(); got == "" {
		t.Fatal("empty Violations.Error() is empty")
	}
	if got := (probe.Violations{one}).Error(); got != one.Error() {
		t.Fatalf("single Violations.Error() = %q", got)
	}
	many := probe.Violations{one, {Path: "age", Rule: "range", Message: probe.MessageRange}}
	if got := many.Error(); !strings.Contains(got, "and 1 more") {
		t.Fatalf("multi Violations.Error() = %q", got)
	}

	report := probe.Report{Violations: many}
	if report.OK() {
		t.Fatal("Report.OK() = true with violations")
	}
	if err := report.Err(); err == nil {
		t.Fatal("Report.Err() = nil with violations")
	}
	if _, ok := errors.AsType[probe.Violations](report.Err()); !ok {
		t.Fatal("Report.Err() is not errors.As-able to Violations")
	}
	if got := report.ByPath("name"); len(got) != 1 || got[0].Rule != "required" {
		t.Fatalf("Report.ByPath(name) = %v", got)
	}
	if got := report.ByPath("missing"); len(got) != 0 {
		t.Fatalf("Report.ByPath(missing) = %v", got)
	}
	paths := report.Paths()
	if len(paths) != 2 || paths[0] != "name" || paths[1] != "age" {
		t.Fatalf("Report.Paths() = %v", paths)
	}

	duplicate := probe.Report{Violations: probe.Violations{one, one}}
	if got := duplicate.Paths(); len(got) != 1 {
		t.Fatalf("Report.Paths() with duplicates = %v", got)
	}
}

func TestMetadataDeterminism(t *testing.T) {
	t.Parallel()

	schema := probe.NewSchema[createUser]("deterministic")
	if err := schema.Add(
		probe.Bind(probe.Length[string]("name", 3, 64), func(user createUser) probe.Field[string] {
			return probe.Present(user.Name)
		}),
		probe.Bind(probe.Range[int]("age", 18, 120), func(user createUser) probe.Field[int] {
			return probe.Present(user.Age)
		}),
		probe.Bind(probe.Enum[string]("role", "admin", "member"), func(user createUser) probe.Field[string] {
			return probe.Present(user.Role)
		}),
	); err != nil {
		t.Fatalf("Schema.Add() = %v", err)
	}

	first := schema.Metadata()
	second := schema.Metadata()
	if len(first) != len(second) {
		t.Fatalf("metadata length %d != %d", len(first), len(second))
	}
	for i := range first {
		if len(first[i].Params) != len(second[i].Params) {
			t.Fatalf("params length differs at %d", i)
		}
		for j := range first[i].Params {
			if first[i].Params[j] != second[i].Params[j] {
				t.Fatalf("param %d/%d differs", i, j)
			}
		}
	}
	if got := first[1].Params[0].Value; got != "18" {
		t.Fatalf("age min param = %q, want 18", got)
	}
	if got := first[1].Params[1].Value; got != "120" {
		t.Fatalf("age max param = %q, want 120", got)
	}
}

func TestConcurrentValidate(t *testing.T) {
	t.Parallel()

	schema := probe.NewSchema[createUser]("concurrent")
	if err := schema.Add(probe.Bind(
		probe.Range[int]("age", 18, 120),
		func(user createUser) probe.Field[int] { return probe.Present(user.Age) },
	)); err != nil {
		t.Fatalf("Schema.Add() = %v", err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				if report := schema.Validate(createUser{Age: 30}); !report.OK() {
					t.Error("concurrent validate reported a violation")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestErrInvalidChain(t *testing.T) {
	t.Parallel()

	wrapped := probe.Metadata{Rule: "length", Message: probe.MessageLength, Paths: []probe.FieldPath{"name"}, Groups: []string{probe.DefaultGroup}}
	if err := wrapped.Validate(); !errors.Is(err, probe.ErrInvalid) {
		t.Fatalf("Metadata.Validate() = %v, want ErrInvalid", err)
	}
}
