// Package validator describes typed validation constraints, field paths,
// groups and machine-readable constraint metadata.
//
// A constraint is data: it names the rule, the field path it applies to and the
// metadata a renderer or an intelligence graph needs to describe it. Validation
// reports violations instead of deciding how a caller presents them.
//
// The public surface is fixed by the ADRs under docs/adr/ and is not stable
// before v0.1.0.
package validator
