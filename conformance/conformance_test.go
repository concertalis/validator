package conformance_test

import (
	"errors"
	"testing"

	"github.com/concertalis/validator"
	"github.com/concertalis/validator/conformance"
)

// person is the whole value the schema cases below validate.
type person struct {
	Name string
	Age  int
}

func presentName(p person) validator.Field[string] { return validator.Present(p.Name) }
func presentAge(p person) validator.Field[int]     { return validator.Present(p.Age) }

func TestObserveProjectsRulesAndPaths(t *testing.T) {
	violations := validator.Violations{
		{Path: "name", Rule: "length", Message: validator.MessageLength},
		{Path: "name", Rule: "pattern", Message: validator.MessagePattern},
		{Path: "age", Rule: "range", Message: validator.MessageRange},
	}

	got := conformance.Observe(violations)
	want := conformance.Outcome{
		Rules: []string{"length", "pattern", "range"},
		Paths: []validator.FieldPath{"name", "name", "age"},
	}
	if !got.Equal(want) {
		t.Fatalf("Observe() = %s, want %s", got, want)
	}
	if got := conformance.Observe(nil); got.String() != "pass" {
		t.Fatalf("Observe(nil) = %s, want pass", got)
	}
}

func TestCheckPresencePassesMatchingCases(t *testing.T) {
	length := validator.Length[string]("name", 3, 8)
	cases := []conformance.PresenceCase[string]{
		{
			Name:  "present value inside bounds",
			Field: validator.Present("ada"),
			Want:  conformance.Outcome{},
		},
		{
			Name:  "present value outside bounds",
			Field: validator.Present("ab"),
			Want: conformance.Outcome{
				Rules: []string{"length"},
				Paths: []validator.FieldPath{"name"},
			},
		},
		{
			Name:  "absent optional field",
			Field: validator.Absent[string](),
			Want:  conformance.Outcome{},
		},
		{
			Name:  "unspecified presence",
			Field: validator.Field[string]{},
			Want: conformance.Outcome{
				Rules: []string{"presence"},
				Paths: []validator.FieldPath{"name"},
			},
		},
	}
	if err := conformance.CheckPresence(length, cases); err != nil {
		t.Fatalf("CheckPresence() = %v, want nil", err)
	}
}

func TestCheckPresenceReportsMismatch(t *testing.T) {
	length := validator.Length[string]("name", 3, 8)
	cases := []conformance.PresenceCase[string]{{
		Name:  "wrong expectation",
		Field: validator.Present("ada"),
		Want: conformance.Outcome{
			Rules: []string{"length"},
			Paths: []validator.FieldPath{"name"},
		},
	}}

	err := conformance.CheckPresence(length, cases)
	if err == nil {
		t.Fatal("CheckPresence() = nil, want a failure")
	}
	if !errors.Is(err, conformance.ErrFailures) {
		t.Fatalf("CheckPresence() = %v, want ErrFailures", err)
	}
}

func TestCheckSchemaGroupSelection(t *testing.T) {
	schema := validator.NewSchema[person]("create_person")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 8), presentName),
		validator.Bind(validator.Range[int]("age", 18, 120).In("update"), presentAge),
	); err != nil {
		t.Fatalf("Add() = %v, want nil", err)
	}

	cases := []conformance.SchemaCase[person]{
		{
			Name:  "default group runs only the ungrouped check",
			Value: person{Name: "ab", Age: 10},
			Want: conformance.Outcome{
				Rules: []string{"length"},
				Paths: []validator.FieldPath{"name"},
			},
		},
		{
			Name:   "named group runs only its own check",
			Value:  person{Name: "ada", Age: 10},
			Groups: []string{"update"},
			Want: conformance.Outcome{
				Rules: []string{"range"},
				Paths: []validator.FieldPath{"age"},
			},
		},
		{
			Name:   "default group named explicitly joins the named group",
			Value:  person{Name: "ab", Age: 10},
			Groups: []string{validator.DefaultGroup, "update"},
			Want: conformance.Outcome{
				Rules: []string{"length", "range"},
				Paths: []validator.FieldPath{"name", "age"},
			},
		},
	}
	if err := conformance.CheckSchema(schema, cases); err != nil {
		t.Fatalf("CheckSchema() = %v, want nil", err)
	}
}

func TestFailuresUnwrap(t *testing.T) {
	if got := (conformance.Failures{}).Error(); got != "conformance: no failures" {
		t.Fatalf("empty Failures.Error() = %q", got)
	}
	if got := (conformance.Failures{}).Unwrap(); got != nil {
		t.Fatalf("empty Failures.Unwrap() = %v, want nil", got)
	}
}
