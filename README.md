# Validator

**Documentation:** <https://concertalis.github.io/validator/> — guides, the public contract ADR and the API reference.

Typed validation constraints, field paths, groups and machine-readable constraint metadata.

> **Status: v0.2.0.** The surface is fixed by
> [ADR 0001](docs/adr/0001-public-contract.md). A later minor version may add
> identifiers and fields; a removal or a signature change is a major version.

## Module

```text
github.com/concertalis/validator
```

Requires Go 1.27 or later. The root package imports only the standard library,
and `descriptor` adds `github.com/concertalis/contracts`; nothing else from the
ecosystem is imported. Validation performs no I/O, so a rule cannot reach a
database, a network or a clock even by accident.

## Usage

A constraint is a value and an accessor is a function, so the compiler checks
that the two agree about the field type. Presence is explicit: `Present("")` is
a supplied empty string, while `Absent[string]()` is a field the input did not
contain.

```go
type createUser struct {
	Name string
	Age  int
}

schema := validator.NewSchema[createUser]("create_user")
if err := schema.Add(
	validator.Bind(validator.Length[string]("name", 3, 64), func(u createUser) validator.Field[string] {
		return validator.Present(u.Name)
	}),
	validator.Bind(validator.Range[int]("age", 18, 120), func(u createUser) validator.Field[int] {
		return validator.Present(u.Age)
	}),
); err != nil {
	return err
}

report := schema.Validate(createUser{Name: "ab", Age: 10})
for _, path := range report.Paths() {
	fmt.Println(path, report.ByPath(path)[0].Rule)
}
// name length
// age range
```

`Validate` with no groups runs `DefaultGroup`. Naming any group runs exactly the
checks that name it, so `schema.Validate(value, "update")` excludes the default
group; pass `validator.DefaultGroup` alongside it to run both.

A failed validation is data, not a Go error: `report.Violations` stays available
for a renderer, and `report.Err()` converts it to one error value that works with
`errors.As`. `Violation.Detail` is for logs; `Violation.Message` is the key a
translation layer resolves, never prose.

Runnable versions live in `example_test.go`, and `go test ./...` executes them.

## Metadata, descriptors and conformance

Each constructor publishes the metadata a generator reads, so an enforceable rule
and a runtime-only one cannot be confused:

```go
length := validator.Length[string]("name", 3, 64).Metadata()
fmt.Println(length.Rule, length.RuntimeOnly()) // length false
```

A schema's metadata can be published as a versioned intelligence descriptor:

```go
record := descriptor.New("create-user", source, descriptor.EvidenceVerifiedStatic, schema.Metadata())
data, err := record.JSON()
```

Adapters such as `http` and `forms` can assert the semantics they rely on with
the [`conformance`](conformance/conformance.go) package:

```go
cases := []conformance.PresenceCase[string]{
	{Name: "absent optional", Field: validator.Absent[string](), Want: conformance.Outcome{}},
}
if err := conformance.CheckPresence(validator.Length[string]("name", 3, 64), cases); err != nil {
	return err
}
```

## What v0.2.0 does not do

- No struct tags and no reflection over values: an accessor per validated field,
  checked at compile time.
- No JSON Schema rendering. `Metadata.SchemaKeywords` says what a generator can
  enforce; `openapi` renders.
- No message catalogs or locales. `translation` owns them; a violation carries a
  key and canonical parameters.
- No global rule registry, no implicit I/O and no diagnostics: `contracts` owns
  the diagnostic shape and `http` maps violations to it.
- No slice length, map length or `time.Time` ordering in the built-ins. Those are
  custom rules in v0.2.0.

## Place in the ecosystem

| | |
|---|---|
| Layer | web |
| Umbrella milestone | M2 |
| Ecosystem dependencies | `contracts` |
| Optional adapters | none |
| Used by | `http`, `forms` |

Every Concertalis component works without the framework distribution, an LLM,
MCP, a network connection or telemetry.

## License

BSD-3-Clause. See [LICENSE](LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
