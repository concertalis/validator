# Changelog

All notable changes to Validator are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this project adheres
to [Semantic Versioning](https://semver.org/).

## [0.2.0] - 2026-12-22

### Changed

- **Breaking:** `descriptor.New` takes a validator name and
  `descriptor.Descriptor.ID` is a kind-prefixed string (`validator:create-user`)
  instead of a `contracts.QualifiedID`. The qualified identifier admits only a
  lowercase alphabet, so a validator named after a Go type could not keep its
  spelling, and the ID could disagree with `Kind`. `Validate` now checks the
  prefix and the subject.

  Before:

  ```go
  id, err := contracts.NewQualifiedID("validator", "create-user")
  if err != nil {
      return err
  }
  record := descriptor.New(id, source, descriptor.EvidenceVerifiedStatic, schema.Metadata())
  ```

  After:

  ```go
  record := descriptor.New("create-user", source, descriptor.EvidenceVerifiedStatic, schema.Metadata())
  ```

## [0.1.1] - 2026-12-03

### Fixed

- The module builds from the published `github.com/concertalis/contracts`
  v0.1.0 instead of a `replace` that pointed at a checkout beside this
  repository. The stand-in was right while `contracts` was unpublished and
  wrong the moment both repositories were public: `go build` failed with
  "replacement directory ../contracts does not exist".

## [0.1.0] - 2026-12-02

### Added

- Typed constraints: `Required`, `Length` over `~string`, `Range` over
  `cmp.Ordered`, `Pattern` and `Enum`, each built by a constructor and published
  with a rule name, message key and the JSON Schema keywords that can enforce it.
  `New` adds a caller's own rule and marks it runtime-only.
- Presence as a value: `Presence` with `PresenceUnspecified`, `PresenceAbsent`,
  `PresenceNull` and `PresencePresent`, and `Field` with `Present`, `Absent` and
  `Null`. A supplied zero value is a value, an absent field is not, and an
  unstated presence is rejected instead of guessed.
- Field paths: `FieldPath` with `RootPath`, `ParsePath`, `Child`, `Index`,
  `Parent` and `Validate`, covering dotted names and repeated bracket indices
  such as `matrix[0][1]`.
- Groups: `DefaultGroup` and `In`, with deterministic selection and insertion
  order in every report.
- Metadata: `Metadata`, `MessageKey`, `Param` and `Params`, derived from the
  constructor and byte-stable because parameters are canonical text.
- Cross-field rules: `CrossField` with `NewCross` and `Over`, for the decisions
  no single field can make.
- Schema composition: `Check`, `Bind` and `Schema`, with `NewSchema`, `Add`,
  `Validate` and `Metadata`. `Bind` is checked at compile time, and a schema is
  safe to validate from many goroutines once construction finishes.
- Reports: `Violation`, `Violations` and `Report` with `OK`, `Err`, `ByPath` and
  `Paths`. A failed validation is data, and `Report.Err` converts it to one error
  value that works with `errors.As`.
- The `descriptor` package: `Descriptor`, `New`, `Validate` and `JSON`, emitting
  versioned validator nodes over `contracts.QualifiedID`, `SchemaVersion` and
  `SourceSpan` with a source span, an evidence category and the constraint
  metadata. It is the only package in the module that imports `contracts`.
- Runnable examples for the primary entry points in `example_test.go`, executed
  by `go test`.
- A `conformance` package with `Outcome`, `Observe`, `CheckPresence` and
  `CheckSchema`, so adapters can assert presence and group semantics in their own
  tests without depending on a testing framework here.
- Repository skeleton: README, LICENSE (BSD-3-Clause), AGENTS.md, SCAFFOLDING.md
  and the Zensical documentation site.

### Notes

- v0.1.0 renders no JSON Schema, formats no message and performs no I/O. It
  publishes the metadata a generator, a renderer or the intelligence graph reads.
- The root package imports only the standard library; `descriptor` adds
  `github.com/concertalis/contracts`.
