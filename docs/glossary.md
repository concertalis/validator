# Glossary

The vocabulary this site uses for constraints and reports, as the
[public contract ADR](adr/0001-public-contract.md) defines it.

## Constraint

A typed validation rule carrying a field path, a message key, its groups and the metadata a schema generator reads.

## Presence

The four-state record of what an input said about a field: unspecified, absent, null or present, where a present zero is still a value.

## Field path

A dotted name with bracketed indices, such as `user.addresses[0].city`, identifying the part of a value a violation refers to.

## Group

A named set of constraints that run together, so a caller can validate a subset such as `create` without running everything.

## Cross-field rule

A rule that runs over the whole value and records the paths it involves, for checks no single field can decide.

## Schema

An immutable, ordered set of constraints built with `Add` and safe to validate from many goroutines once construction finishes.

## Report

The ordered result of a validation run, indexing violations by their primary field path.

## Metadata

The derived description of a constraint: its paths, rule name, message key, canonical parameters and JSON Schema keywords.
