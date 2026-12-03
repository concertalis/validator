package validator

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// signup is the whole value the cross-field rules below decide over.
type signup struct {
	Password string
	Confirm  string
	Start    string
	End      string
}

func TestCrossFieldRunsWholeValueRule(t *testing.T) {
	matches := NewCross("password_matches", func(v signup) error {
		if v.Password != v.Confirm {
			return errors.New("password and confirmation differ")
		}
		return nil
	}).Over(FieldPath("password"), FieldPath("confirm"))

	if err := matches.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}

	if got := matches.Run(signup{Password: "s3cret", Confirm: "s3cret"}); len(got) != 0 {
		t.Fatalf("Run(matching) = %v, want no violations", got)
	}

	got := matches.Run(signup{Password: "s3cret", Confirm: "other"})
	if len(got) != 1 {
		t.Fatalf("Run(differing) = %v, want one violation", got)
	}
	if got[0].Rule != "password_matches" {
		t.Fatalf("violation rule = %q, want password_matches", got[0].Rule)
	}
	if got[0].Message != MessageCrossField {
		t.Fatalf("violation message = %q, want %q", got[0].Message, MessageCrossField)
	}
	if got[0].Detail != "password and confirmation differ" {
		t.Fatalf("violation detail = %q, want the rule's error text", got[0].Detail)
	}
}

func TestCrossFieldNamesEveryDeclaredPath(t *testing.T) {
	paths := []FieldPath{"start", "end", "window"}
	ordered := NewCross("date_order", func(v signup) error {
		if v.Start > v.End {
			return errors.New("start is after end")
		}
		return nil
	}).Over(paths...)

	failed := ordered.Run(signup{Start: "2026-12-02", End: "2026-12-01"})
	if len(failed) != 1 {
		t.Fatalf("Run(inverted) = %v, want one violation", failed)
	}

	named := append([]FieldPath{failed[0].Path}, failed[0].Related...)
	if !reflect.DeepEqual(named, paths) {
		t.Fatalf("violation names %v, want every declared path %v", named, paths)
	}

	if got := ordered.Metadata().Paths; !reflect.DeepEqual(got, paths) {
		t.Fatalf("Metadata().Paths = %v, want %v", got, paths)
	}

	// A single declared path is the violation's path and needs no Related list.
	single := NewCross("required_pair", func(signup) error { return errors.New("no") }).Over("password")
	got := single.Run(signup{})
	if len(got) != 1 || got[0].Path != "password" || len(got[0].Related) != 0 {
		t.Fatalf("single-path failure = %+v, want path password and no related paths", got)
	}
}

func TestCrossFieldGroupSelectionGatesRun(t *testing.T) {
	create := NewCross("password_matches", func(signup) error { return nil }).
		Over("password", "confirm").
		In("create")

	// The schema runs a check only when one of its groups is requested. The
	// default run (no group named) must not reach a rule that names create.
	run := func(c CrossField[signup], groups ...string) Violations {
		if !groupSelected(c.Groups(), groups) {
			return nil
		}
		return c.Run(signup{})
	}

	calls := 0
	counted := NewCross("counted", func(signup) error {
		calls++
		return errors.New("failed")
	}).Over("password").In("create")

	if got := run(counted); len(got) != 0 || calls != 0 {
		t.Fatalf("default run of a create-only rule = %v with %d calls, want no run", got, calls)
	}
	if got := run(counted, "update"); len(got) != 0 || calls != 0 {
		t.Fatalf("update run of a create-only rule = %v with %d calls, want no run", got, calls)
	}
	if got := run(counted, "create"); len(got) != 1 || calls != 1 {
		t.Fatalf("create run = %v with %d calls, want one run", got, calls)
	}

	// An ungrouped rule belongs to DefaultGroup and runs under a bare Validate.
	ungrouped := NewCross("ungrouped", func(signup) error { return nil }).Over("password")
	if !groupSelected(ungrouped.Groups(), nil) {
		t.Fatal("an ungrouped rule did not run under the default group")
	}
	if groupSelected(ungrouped.Groups(), []string{"create"}) {
		t.Fatal("an ungrouped rule ran under a named group")
	}
	if !groupSelected(create.Groups(), []string{"update", "create"}) {
		t.Fatal("a rule naming create did not run when create was one of several groups")
	}
}

func TestCrossFieldMalformedConstruction(t *testing.T) {
	ok := func(signup) error { return nil }
	valid := NewCross("valid", ok).Over("password")

	tests := []struct {
		build func() CrossField[signup]
		name  string
		wants string
	}{
		{func() CrossField[signup] { return NewCross[signup]("named", nil).Over("password") }, "no rule", "has no rule"},
		{func() CrossField[signup] { return NewCross("", ok).Over("password") }, "no name", "has no name"},
		{func() CrossField[signup] { return NewCross("unnamed_paths", ok) }, "no path", "names no path"},
		{func() CrossField[signup] { return NewCross("bad_path", ok).Over("not a path") }, "bad path", "path"},
		{func() CrossField[signup] { return valid.In("") }, "empty group", "empty group name"},
		{func() CrossField[signup] { return valid.In("create", "create") }, "duplicate group", "duplicate group"},
		{func() CrossField[signup] { return valid.WithMessage("") }, "no message", "no message key"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.build().Validate()
			if err == nil {
				t.Fatal("Validate() = nil, want a malformed-rule error")
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Validate() = %v, want an error wrapping ErrInvalid", err)
			}
			if !strings.Contains(err.Error(), test.wants) {
				t.Fatalf("Validate() = %q, want it to mention %q", err, test.wants)
			}
		})
	}

	if err := valid.Validate(); err != nil {
		t.Fatalf("the valid rule reported %v, want nil", err)
	}
}

func TestCrossFieldRunWithoutRuleDoesNotPanic(t *testing.T) {
	malformed := NewCross[signup]("half_built", nil).Over("password")
	got := malformed.Run(signup{})
	if len(got) != 1 {
		t.Fatalf("Run() on a rule without a function = %v, want one violation", got)
	}
	if got[0].Rule != "half_built" || !strings.Contains(got[0].Detail, "no function") {
		t.Fatalf("Run() violation = %+v, want it to name the missing function", got[0])
	}
}

func TestCrossFieldMetadataIsRuntimeOnly(t *testing.T) {
	rule := NewCross("date_order", func(signup) error { return nil }).
		Over("start", "end").
		In("create", "submit").
		WithMessage(MessageCrossField)

	metadata := rule.Metadata()
	if err := metadata.Validate(); err != nil {
		t.Fatalf("Metadata().Validate() = %v, want nil", err)
	}
	if !metadata.RuntimeOnly() {
		t.Fatal("Metadata().RuntimeOnly() = false, want true: no keyword enforces a Go function")
	}
	if len(metadata.SchemaKeywords) != 0 {
		t.Fatalf("Metadata().SchemaKeywords = %v, want none", metadata.SchemaKeywords)
	}
	if len(metadata.Params) != 0 {
		t.Fatalf("Metadata().Params = %v, want none", metadata.Params)
	}
	if metadata.Rule != "date_order" || metadata.Message != MessageCrossField {
		t.Fatalf("Metadata() = %+v, want rule date_order and %s", metadata, MessageCrossField)
	}
	if want := []FieldPath{"start", "end"}; !reflect.DeepEqual(metadata.Paths, want) {
		t.Fatalf("Metadata().Paths = %v, want %v", metadata.Paths, want)
	}
	if want := []string{"create", "submit"}; !reflect.DeepEqual(metadata.Groups, want) {
		t.Fatalf("Metadata().Groups = %v, want %v", metadata.Groups, want)
	}
}

func TestCrossFieldBuildersCopy(t *testing.T) {
	base := NewCross("date_order", func(signup) error { return nil }).Over("start", "end")

	custom := base.WithMessage(MessageCustom)
	if base.Metadata().Message != MessageCrossField {
		t.Fatalf("base message = %q, want %q after WithMessage on a copy", base.Metadata().Message, MessageCrossField)
	}
	if custom.Metadata().Message != MessageCustom {
		t.Fatalf("copy message = %q, want %q", custom.Metadata().Message, MessageCustom)
	}

	grouped := base.In("create")
	if want := []string{DefaultGroup}; !reflect.DeepEqual(base.Groups(), want) {
		t.Fatalf("base groups = %v, want %v after In on a copy", base.Groups(), want)
	}
	if want := []string{"create"}; !reflect.DeepEqual(grouped.Groups(), want) {
		t.Fatalf("copy groups = %v, want %v", grouped.Groups(), want)
	}

	paths := base.Paths()
	paths[0] = "tampered"
	if got := base.Paths()[0]; got != "start" {
		t.Fatalf("Paths() shared its backing array: base path 0 = %q, want start", got)
	}
}
