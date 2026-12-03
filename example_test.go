package validator_test

import (
	"errors"
	"fmt"

	"github.com/concertalis/validator"
)

// createUser is the whole value the examples below validate.
type createUser struct {
	Name     string
	Password string
	Confirm  string
	Age      int
}

func exampleName(u createUser) validator.Field[string] { return validator.Present(u.Name) }
func exampleAge(u createUser) validator.Field[int]     { return validator.Present(u.Age) }

// ExampleNewSchema builds a schema from bound constraints and reads the failing
// paths from its report.
func ExampleNewSchema() {
	schema := validator.NewSchema[createUser]("create_user")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 8), exampleName),
		validator.Bind(validator.Range[int]("age", 18, 120), exampleAge),
	); err != nil {
		fmt.Println("add:", err)
		return
	}

	report := schema.Validate(createUser{Name: "ab", Age: 10})
	for _, path := range report.Paths() {
		fmt.Println(path, report.ByPath(path)[0].Rule)
	}
	// Output:
	// name length
	// age range
}

// ExampleBind ties a constraint to a typed accessor. Bind is checked at compile
// time: a constraint over int cannot be bound to a field of type string.
func ExampleBind() {
	check := validator.Bind(validator.Range[int]("age", 18, 120), exampleAge)
	if err := check.Validate(); err != nil {
		fmt.Println("validate:", err)
		return
	}

	violations := check.Run(createUser{Age: 10})
	fmt.Println(violations[0].Path, violations[0].Rule)
	// Output:
	// age range
}

// ExampleConstraint_Check shows the presence switch: a present zero value is a
// value, an absent field passes an optional constraint, and an unstated presence
// is always a violation.
func ExampleConstraint_Check() {
	length := validator.Length[string]("name", 3, 8)
	for _, field := range []validator.Field[string]{
		validator.Present("ada"),
		validator.Present("ab"),
		validator.Absent[string](),
		{},
	} {
		violations := length.Check(field)
		if len(violations) == 0 {
			fmt.Println(field.Presence, "ok")
			continue
		}
		fmt.Println(field.Presence, violations[0].Rule)
	}
	// Output:
	// present ok
	// present length
	// absent ok
	// unspecified presence
}

// ExampleCrossField_Run runs one rule over the whole value. The first declared
// path is the violation's path and the rest are its related paths.
func ExampleCrossField_Run() {
	matches := validator.NewCross("password_matches", func(u createUser) error {
		if u.Password != u.Confirm {
			return errors.New("password and confirmation differ")
		}
		return nil
	}).Over("password", "confirm")

	violations := matches.Run(createUser{Password: "s3cret", Confirm: "other"})
	fmt.Println(violations[0].Path, violations[0].Related, violations[0].Rule)
	// Output:
	// password [confirm] password_matches
}

// ExampleReport reads a report as data, then converts it to one error value
// that works with errors.As.
func ExampleReport() {
	schema := validator.NewSchema[createUser]("create_user")
	if err := schema.Add(
		validator.Bind(validator.Length[string]("name", 3, 8), exampleName),
	); err != nil {
		fmt.Println("add:", err)
		return
	}

	report := schema.Validate(createUser{Name: "ab"})
	fmt.Println(report.OK())
	fmt.Println(report.Paths())
	fmt.Println(report.Err())

	var violations validator.Violations
	fmt.Println(errors.As(report.Err(), &violations), len(violations))
	// Output:
	// false
	// [name]
	// name: length (validator.length)
	// true 1
}
