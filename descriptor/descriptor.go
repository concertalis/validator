// Package descriptor publishes the versioned records an intelligence graph
// ingests for validator nodes.
//
// A descriptor is a static fact: a qualified identifier, the node kind, the
// source region the schema was declared in, the evidence category and the
// constraint metadata that was derived from constructors. It carries no runtime
// observation, so the evidence category is always one of verified static,
// declared or inferred.
//
// This package is the only place in the module that imports
// github.com/concertalis/contracts; the root validator package stays a standard
// library leaf.
package descriptor

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/concertalis/contracts"

	"github.com/concertalis/validator"
)

// NodeKindValidator is the graph node kind from specification §12.1. It is the
// same literal intelligence declares as NodeValidator.
const NodeKindValidator = "validator"

// descriptorSchemaVersion is the version of the JSON shape this package writes.
// It is 1.0.0, written on the wire as the number 1, matching the
// "schema_version": 1 form in specification §12.3.
var descriptorSchemaVersion = contracts.SchemaVersion{Major: 1}

// CurrentSchemaVersion returns the descriptor schema version this package
// writes.
func CurrentSchemaVersion() contracts.SchemaVersion {
	return descriptorSchemaVersion
}

// Evidence is the category a descriptor's facts fall into. It is the
// intelligence ADR's static half of the confidence vocabulary.
type Evidence string

const (
	// EvidenceVerifiedStatic is a fact read from the source itself.
	EvidenceVerifiedStatic Evidence = "verified static"
	// EvidenceDeclared is a fact the source states about itself.
	EvidenceDeclared Evidence = "declared"
	// EvidenceInferred is a fact an analyzer derived without the source saying
	// it directly.
	EvidenceInferred Evidence = "inferred"
)

// Validate rejects a category this package never emits. Observed runtime and
// unknown are absent on purpose: descriptors describe declarations, not runs.
func (e Evidence) Validate() error {
	switch e {
	case EvidenceVerifiedStatic, EvidenceDeclared, EvidenceInferred:
		return nil
	default:
		return fmt.Errorf("%w: evidence %q is not verified static, declared or inferred", ErrInvalid, string(e))
	}
}

// ErrInvalid is wrapped by every malformed descriptor.
var ErrInvalid = errors.New("descriptor: invalid descriptor")

// validateID checks that a node ID names the validator kind and carries a
// subject. The grammar is <kind-prefix>:<subject>, split at the first colon, and
// container ADR 0003 §4 fixes it; nothing after the colon is read as structure.
func validateID(id string) error {
	prefix, subject, ok := strings.Cut(id, ":")
	if !ok {
		return errors.New("want <kind>:<subject>")
	}
	if prefix != NodeKindValidator {
		return fmt.Errorf("prefix %q is not %q", prefix, NodeKindValidator)
	}
	if strings.TrimSpace(subject) == "" {
		return errors.New("want a subject after the kind prefix")
	}
	return nil
}

// Param is one named constraint argument in canonical text.
type Param struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Constraint is the wire form of one validator.Metadata entry. It is declared
// here so the descriptor JSON keys stay snake_case and independent of the Go
// field names in validator.Metadata.
type Constraint struct {
	Paths          []string `json:"paths"`
	Rule           string   `json:"rule"`
	Message        string   `json:"message"`
	Params         []Param  `json:"params,omitempty"`
	Groups         []string `json:"groups"`
	SchemaKeywords []string `json:"schema_keywords,omitempty"`
	RuntimeOnly    bool     `json:"runtime_only"`
}

// ConstraintFrom converts one metadata entry to its wire form. Parameters and
// keywords keep their constructor order, so the output is byte-stable.
func ConstraintFrom(metadata validator.Metadata) Constraint {
	constraint := Constraint{
		Paths:          make([]string, 0, len(metadata.Paths)),
		Rule:           metadata.Rule,
		Message:        string(metadata.Message),
		Groups:         slices.Clone(metadata.Groups),
		SchemaKeywords: slices.Clone(metadata.SchemaKeywords),
		RuntimeOnly:    metadata.RuntimeOnly(),
	}
	for _, path := range metadata.Paths {
		constraint.Paths = append(constraint.Paths, path.String())
	}
	for _, param := range metadata.Params {
		constraint.Params = append(constraint.Params, Param{Name: param.Name, Value: param.Value})
	}
	return constraint
}

// ConstraintsFrom converts metadata in order.
func ConstraintsFrom(metadata []validator.Metadata) []Constraint {
	constraints := make([]Constraint, 0, len(metadata))
	for _, entry := range metadata {
		constraints = append(constraints, ConstraintFrom(entry))
	}
	return constraints
}

// validate checks the parts of a wire constraint a reader relies on.
func (c Constraint) validate() error {
	if c.Rule == "" {
		return fmt.Errorf("%w: constraint has no rule name", ErrInvalid)
	}
	if c.Message == "" {
		return fmt.Errorf("%w: rule %q has no message key", ErrInvalid, c.Rule)
	}
	if len(c.Paths) == 0 {
		return fmt.Errorf("%w: rule %q has no path", ErrInvalid, c.Rule)
	}
	for _, path := range c.Paths {
		if err := validator.FieldPath(path).Validate(); err != nil {
			return fmt.Errorf("%w: rule %q: %w", ErrInvalid, c.Rule, err)
		}
	}
	if len(c.Groups) == 0 {
		return fmt.Errorf("%w: rule %q has no group", ErrInvalid, c.Rule)
	}
	return nil
}

// Descriptor is one validator node published to the intelligence graph.
//
//nolint:govet // fieldalignment: the wire order is the contract
type Descriptor struct {
	SchemaVersion contracts.SchemaVersion `json:"schema_version"`
	ID            string                  `json:"id"`
	Kind          string                  `json:"kind"`
	Source        contracts.SourceSpan    `json:"source"`
	Evidence      Evidence                `json:"evidence"`
	Constraints   []Constraint            `json:"constraints"`
}

// New builds a descriptor for a validator node. Kind is fixed to
// NodeKindValidator and SchemaVersion to CurrentSchemaVersion, so a caller
// cannot publish a node of another kind or an unversioned record. The name
// becomes the subject of the node ID: validator:create-user.
func New(name string, source contracts.SourceSpan, evidence Evidence, metadata []validator.Metadata) Descriptor {
	return Descriptor{
		SchemaVersion: CurrentSchemaVersion(),
		ID:            NodeKindValidator + ":" + name,
		Kind:          NodeKindValidator,
		Source:        source,
		Evidence:      evidence,
		Constraints:   ConstraintsFrom(metadata),
	}
}

// Validate reports a descriptor that cannot be published: an unknown schema
// version, a malformed identifier, the wrong kind, a missing source region, a
// non-static evidence category or a malformed constraint.
func (d Descriptor) Validate() error {
	if err := d.SchemaVersion.Validate(); err != nil {
		return fmt.Errorf("%w: schema version: %w", ErrInvalid, err)
	}
	if err := validateID(d.ID); err != nil {
		return fmt.Errorf("%w: identifier: %w", ErrInvalid, err)
	}
	if d.Kind != NodeKindValidator {
		return fmt.Errorf("%w: kind %q is not %q", ErrInvalid, d.Kind, NodeKindValidator)
	}
	if d.Source.File == "" {
		return fmt.Errorf("%w: %s has no source file", ErrInvalid, d.ID)
	}
	if err := d.Source.Validate(); err != nil {
		return fmt.Errorf("%w: source: %w", ErrInvalid, err)
	}
	if err := d.Evidence.Validate(); err != nil {
		return err
	}
	for i, constraint := range d.Constraints {
		if err := constraint.validate(); err != nil {
			return fmt.Errorf("%w: constraint %d: %w", ErrInvalid, i, err)
		}
	}
	return nil
}

// JSON renders the descriptor as indented JSON with a trailing newline. The
// output is byte-stable: every list keeps its order and no map is involved.
func (d Descriptor) JSON() ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("descriptor: marshal %s: %w", d.ID, err)
	}
	return append(data, '\n'), nil
}
