package validator_test

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/concertalis/validator"
)

// account is the whole value the schema tests validate.
type account struct {
	Name     string
	Password string
	Confirm  string
	Age      int
}

func presentName(a account) validator.Field[string] { return validator.Present(a.Name) }
func presentAge(a account) validator.Field[int]     { return validator.Present(a.Age) }
func presentPassword(a account) validator.Field[string] {
	return validator.Present(a.Password)
}

func TestSchemaName(t *testing.T) {
	if got := validator.NewSchema[account]("create_account").Name(); got != "create_account" {
		t.Fatalf("Name() = %q, want create_account", got)
	}
}

func TestSchemasRunBoundConstraints(t *testing.T) {
	schema := validator.NewSchema[account]("create_account")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 64), presentName),
		validator.Bind(validator.Range[int]("age", 18, 120), presentAge),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	if report := schema.Validate(account{Name: "ada", Age: 36}); !report.OK() {
		t.Fatalf("Validate(valid) = %v, want a pass", report.Violations)
	}

	report := schema.Validate(account{Name: "ab", Age: 10})
	if want := []validator.FieldPath{"name", "age"}; !reflect.DeepEqual(report.Paths(), want) {
		t.Fatalf("Validate(invalid).Paths() = %v, want %v", report.Paths(), want)
	}
	if got := report.ByPath("name"); len(got) != 1 || got[0].Rule != "length" {
		t.Fatalf("ByPath(name) = %v, want one length violation", got)
	}
	if got := report.ByPath("age"); len(got) != 1 || got[0].Rule != "range" {
		t.Fatalf("ByPath(age) = %v, want one range violation", got)
	}
}

func TestSchemaOrderingIsInsertionThenRule(t *testing.T) {
	schema := validator.NewSchema[account]("ordered")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 5), presentName),
		validator.Bind(validator.New[string]("name", "not_reserved", func(value string) error {
			return errors.New("reserved name")
		}), presentName),
		validator.Bind(validator.Range[int]("age", 18, 120), presentAge),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	report := schema.Validate(account{Name: "abcdef", Age: 10})
	wantPaths := []validator.FieldPath{"name", "name", "age"}
	wantRules := []string{"length", "not_reserved", "range"}

	var paths []validator.FieldPath
	var rules []string
	for _, violation := range report.Violations {
		paths = append(paths, violation.Path)
		rules = append(rules, violation.Rule)
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("violation paths = %v, want insertion order %v", paths, wantPaths)
	}
	if !reflect.DeepEqual(rules, wantRules) {
		t.Fatalf("violation rules = %v, want rule order %v", rules, wantRules)
	}
	if want := []validator.FieldPath{"name", "age"}; !reflect.DeepEqual(report.Paths(), want) {
		t.Fatalf("Paths() = %v, want each path once in first-violation order %v", report.Paths(), want)
	}
}

func TestSchemaGroupFiltering(t *testing.T) {
	calls := 0
	schema := validator.NewSchema[account]("create_account")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 1, 64).In("create"), presentName),
		validator.Bind(validator.Length[string]("password", 12, 128), presentPassword),
		validator.NewCross("password_matches", func(a account) error {
			calls++
			if a.Password != a.Confirm {
				return errors.New("password and confirmation differ")
			}
			return nil
		}).Over("password", "confirm").In("create"),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	value := account{Name: "ada", Password: "short", Confirm: "other"}

	// The default run selects only the ungrouped password length check. The two
	// create-only checks do not run, so the cross-field function is never called.
	defaultReport := schema.Validate(value)
	if calls != 0 {
		t.Fatalf("default Validate called the create-only cross-field rule %d times, want 0", calls)
	}
	if want := []validator.FieldPath{"password"}; !reflect.DeepEqual(defaultReport.Paths(), want) {
		t.Fatalf("default Validate paths = %v, want only %v", defaultReport.Paths(), want)
	}

	// The create run selects the two create checks and not the default one.
	createReport := schema.Validate(value, "create")
	if calls != 1 {
		t.Fatalf("create Validate called the cross-field rule %d times, want 1", calls)
	}
	if got := createReport.ByPath("name"); len(got) != 0 {
		t.Fatalf("create Validate reported name %v, want none: the name check is create-only and the value is valid", got)
	}
	// password carries one violation, the cross-field rule. The ungrouped length
	// check would also fail for "short", so its absence proves it did not run.
	password := createReport.ByPath("password")
	if len(password) != 1 || password[0].Rule != "password_matches" {
		t.Fatalf("ByPath(password) = %v, want only the cross-field violation: the ungrouped length check must not run under create", password)
	}
	if got := createReport.ByPath("name"); len(got) != 0 {
		t.Fatalf("create Validate reported name %v, want none: the name value is valid", got)
	}
	if !reflect.DeepEqual(password[0].Related, []validator.FieldPath{"confirm"}) {
		t.Fatalf("create violation = %+v, want the cross-field rule naming password and confirm", password[0])
	}

	// A run that names several groups runs every check one of them names. Default
	// is not implied, so the ungrouped length check still stays out.
	both := schema.Validate(value, "update", "create")
	if got := both.ByPath("password"); len(got) != 1 || got[0].Rule != "password_matches" {
		t.Fatalf("multi-group ByPath(password) = %v, want only the cross-field violation", got)
	}

	// Naming default explicitly selects the ungrouped check alongside create's.
	withDefault := schema.Validate(value, "create", "default")
	if got := withDefault.ByPath("password"); len(got) != 2 {
		t.Fatalf("create+default ByPath(password) = %v, want the cross-field and length violations", got)
	}
}

func TestSchemaAddStoresNothingWhenMalformed(t *testing.T) {
	good := validator.Bind(validator.Length[string]("name", 3, 64), presentName)
	bad := validator.Bind(validator.Length[string]("name", 5, 3), presentName)

	fresh := validator.NewSchema[account]("fresh")
	err := fresh.Add(good, bad)
	if err == nil {
		t.Fatal("Add(good, malformed) = nil, want an error")
	}
	if !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Add(good, malformed) = %v, want an error wrapping ErrInvalid", err)
	}
	if got := fresh.Metadata(); len(got) != 0 {
		t.Fatalf("Metadata() = %v, want no stored checks after a malformed Add", got)
	}
	if report := fresh.Validate(account{Name: "ab"}); !report.OK() {
		t.Fatalf("Validate() = %v, want a pass: nothing was stored", report.Violations)
	}

	schema := validator.NewSchema[account]("partial")
	if err := schema.Add(good); err != nil {
		t.Fatalf("Add(good) = %v, want nil", err)
	}
	if err := schema.Add(good, bad); err == nil {
		t.Fatal("Add(good, malformed) = nil, want an error")
	}
	if got := len(schema.Metadata()); got != 1 {
		t.Fatalf("stored %d checks, want the 1 added by the earlier successful Add", got)
	}

	if err := schema.Add(nil); err == nil || !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Add(nil) = %v, want an error wrapping ErrInvalid", err)
	}
}

func TestSchemaRejectsBindingWithoutAccessor(t *testing.T) {
	unbound := validator.Bind[account, string](validator.Required[string]("name"), nil)
	if err := unbound.Validate(); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Validate() = %v, want an error wrapping ErrInvalid", err)
	}

	schema := validator.NewSchema[account]("unbound")
	if err := schema.Add(unbound); !errors.Is(err, validator.ErrInvalid) {
		t.Fatalf("Add(unbound) = %v, want an error wrapping ErrInvalid", err)
	}
	if got := len(schema.Metadata()); got != 0 {
		t.Fatalf("stored %d checks, want 0", got)
	}

	// Run does not panic on the same malformed check; it reports a violation.
	got := unbound.Run(account{})
	if len(got) != 1 || got[0].Path != "name" || got[0].Detail != "bound check has no accessor" {
		t.Fatalf("Run() = %v, want one violation naming the missing accessor", got)
	}
}

func TestSchemaMetadataIsOrderedAndStable(t *testing.T) {
	schema := validator.NewSchema[account]("create_account")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 64), presentName),
		validator.Bind(validator.Range[int]("age", 18, 120), presentAge),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	first := schema.Metadata()
	second := schema.Metadata()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("Metadata() changed between calls:\nfirst  %+v\nsecond %+v", first, second)
	}
	if len(first) != 2 || first[0].Rule != "length" || first[1].Rule != "range" {
		t.Fatalf("Metadata() = %+v, want length then range in insertion order", first)
	}
	if want := []validator.FieldPath{"name"}; !reflect.DeepEqual(first[0].Paths, want) {
		t.Fatalf("first metadata paths = %v, want %v", first[0].Paths, want)
	}
	if param, ok := first[0].Params.Get("max"); !ok || param.Value != "64" {
		t.Fatalf("first metadata max = %+v, want 64", param)
	}
}

func TestSchemaAddCopiesTheChecksItStores(t *testing.T) {
	length := validator.Bind(validator.Length[string]("name", 3, 64), presentName)
	age := validator.Bind(validator.Range[int]("age", 18, 120), presentAge)
	replacement := validator.Bind(validator.Range[int]("age", 0, 1), presentAge)

	checks := []validator.Check[account]{length, age}
	schema := validator.NewSchema[account]("copied")
	if err := schema.Add(checks...); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	checks[1] = replacement
	if report := schema.Validate(account{Name: "ada", Age: 36}); !report.OK() {
		t.Fatalf("Validate() = %v, want a pass: Add must not alias the caller's slice", report.Violations)
	}
}

func TestSchemaValidateIsGoroutineSafe(t *testing.T) {
	schema := validator.NewSchema[account]("concurrent")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 64), presentName),
		validator.Bind(validator.Range[int]("age", 18, 120), presentAge),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	const goroutines = 16
	const iterations = 50
	want := []validator.FieldPath{"name", "age"}

	var wg sync.WaitGroup
	failures := make(chan string, goroutines)
	for range goroutines {
		wg.Go(func() {
			for range iterations {
				report := schema.Validate(account{Name: "ab", Age: 10})
				if !reflect.DeepEqual(report.Paths(), want) {
					failures <- "concurrent Validate returned unexpected violations"
					return
				}
			}
		})
	}
	wg.Wait()
	close(failures)
	for failure := range failures {
		t.Fatal(failure)
	}
}
