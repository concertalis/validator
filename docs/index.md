# Validator: typed validation constraints for Go

Validator is a Go library of typed constraints, field paths, groups and
cross-field rules for the Concertalis ecosystem, with machine-readable
constraint metadata. It is for the authors of applications, HTTP layers and
form renderers who need a validation result another component can read, rather
than a message string formatted at the call site.

> **Status: v0.1.0.** The public API is implemented and tested; the
> [public contract ADR](adr/0001-public-contract.md) fixes the v0.1.0 surface.

## What belongs here

`validator` describes constraints as data and checks values against them:

- **Constraints.** Typed validation rules that carry machine-readable metadata
  so a form renderer, an HTTP layer or an intelligence graph can read the rule
  instead of guessing from a string tag.
- **Field paths.** Stable names for the part of a value a violation refers to.
- **Groups.** Named sets of constraints that run together, so a caller can
  validate a subset of a struct.
- **Reports.** Violations that name the field, the rule and the reason, without
  prescribing how a caller presents them.

```mermaid
flowchart LR
    field["Field: value and Presence"] --> constraint["Constraint"]
    constraint --> bound["Bind: Check"]
    bound --> schema["Schema"]
    schema --> validate["Schema.Validate(value, groups)"]
    cross["CrossField"] -->|"whole value, inside Validate"| validate
    validate --> violations["Violations"]
    violations --> report["Report"]
    report --> consumer["HTTP layer or form renderer"]
```

A per-field constraint and a cross-field rule meet at the same `Validate` call, so
a schema reports both through one `Violations` slice and a caller reads
`Report.ByPath` instead of parsing a message string.

## Module

```text
github.com/concertalis/validator
```

`validator` imports `contracts` and nothing else from the ecosystem. Optional
adapters do not exist yet; any that appear later live in separate modules under
`adapters/` so the core stays dependency-light.

## Install

```bash
go get github.com/concertalis/validator
```

## Development

Drun is the project entrypoint:

```bash
xdrun --list
xdrun ci
```

`xdrun ci` runs formatting, static analysis, linting, tests, security checks and
the strict documentation build. The library has no CLI, so there is no binary to
build or package.

## License

BSD-3-Clause. See [LICENSE](https://github.com/concertalis/validator/blob/master/LICENSE).

---

Part of the Concertalis ecosystem. A Phillarmonic Software project.
