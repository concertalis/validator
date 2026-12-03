package validator_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/concertalis/validator"
)

func reportViolation(path validator.FieldPath, rule string) validator.Violation {
	return validator.Violation{Path: path, Rule: rule, Message: validator.MessageCustom}
}

func TestReportOKAndErr(t *testing.T) {
	passed := validator.Report{}
	if !passed.OK() {
		t.Fatal("empty Report.OK() = false, want true")
	}
	if err := passed.Err(); err != nil {
		t.Fatalf("empty Report.Err() = %v, want nil", err)
	}

	failed := validator.Report{Violations: validator.Violations{
		reportViolation("name", "length"),
	}}
	if failed.OK() {
		t.Fatal("failing Report.OK() = true, want false")
	}

	err := failed.Err()
	if err == nil {
		t.Fatal("failing Report.Err() = nil, want the violations")
	}

	var violations validator.Violations
	if !errors.As(err, &violations) {
		t.Fatalf("errors.As(%v, *Violations) = false, want true", err)
	}
	if len(violations) != 1 || violations[0].Path != "name" || violations[0].Rule != "length" {
		t.Fatalf("errors.As captured %v, want the report's one name/length violation", violations)
	}
	if !strings.Contains(err.Error(), "name: length") {
		t.Fatalf("Err().Error() = %q, want it to name the path and rule", err)
	}
}

func TestReportErrIsNilExactlyWhenOK(t *testing.T) {
	reports := []validator.Report{
		{},
		{Violations: validator.Violations{}},
		{Violations: validator.Violations{reportViolation("name", "length")}},
		{Violations: validator.Violations{
			reportViolation("name", "length"),
			reportViolation("age", "range"),
		}},
	}

	for i, report := range reports {
		err := report.Err()
		if report.OK() != (err == nil) {
			t.Fatalf("report %d: OK() = %v but Err() = %v, want Err nil exactly when OK", i, report.OK(), err)
		}
	}
}

func TestReportPathsDeduplicatesInFirstViolationOrder(t *testing.T) {
	report := validator.Report{Violations: validator.Violations{
		reportViolation("email", "length"),
		reportViolation("name", "required"),
		reportViolation("email", "pattern"),
		reportViolation("age", "range"),
		reportViolation("name", "length"),
	}}

	want := []validator.FieldPath{"email", "name", "age"}
	if got := report.Paths(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Paths() = %v, want each path once in first-violation order %v", got, want)
	}

	if got := (validator.Report{}).Paths(); len(got) != 0 {
		t.Fatalf("empty Report.Paths() = %v, want none", got)
	}
}

func TestReportPathsNamesTheViolationPathOnly(t *testing.T) {
	// A cross-field violation names its other paths as Related. Those are context
	// on the violation, not additional failing paths for Paths().
	report := validator.Report{Violations: validator.Violations{{
		Path:    "password",
		Rule:    "password_matches",
		Message: validator.MessageCrossField,
		Related: []validator.FieldPath{"confirm"},
	}}}

	if got := report.Paths(); !reflect.DeepEqual(got, []validator.FieldPath{"password"}) {
		t.Fatalf("Paths() = %v, want only the violation's own path", got)
	}
}

func TestReportByPath(t *testing.T) {
	report := validator.Report{Violations: validator.Violations{
		reportViolation("name", "required"),
		reportViolation("email", "length"),
		reportViolation("name", "length"),
	}}

	name := report.ByPath("name")
	if len(name) != 2 || name[0].Rule != "required" || name[1].Rule != "length" {
		t.Fatalf("ByPath(name) = %v, want required then length in report order", name)
	}
	if got := report.ByPath("email"); len(got) != 1 || got[0].Rule != "length" {
		t.Fatalf("ByPath(email) = %v, want the one length violation", got)
	}
	if got := report.ByPath("age"); len(got) != 0 {
		t.Fatalf("ByPath(age) = %v, want none", got)
	}
}

func TestViolationErrorNamesPathRuleAndKey(t *testing.T) {
	violation := reportViolation("user.addresses[0].city", "length")
	if got, want := violation.Error(), "user.addresses[0].city: length (validator.custom)"; got != want {
		t.Fatalf("Violation.Error() = %q, want %q", got, want)
	}
}
