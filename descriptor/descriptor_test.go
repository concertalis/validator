package descriptor_test

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/concertalis/contracts"

	"github.com/concertalis/validator"
	"github.com/concertalis/validator/descriptor"
)

var update = flag.Bool("update", false, "rewrite golden files")

const goldenPath = "testdata/create-user.golden"

// createUserMetadata is the metadata a schema over a user creation request
// publishes: two enforceable rules and one runtime-only rule.
func createUserMetadata(t *testing.T) []validator.Metadata {
	t.Helper()
	pattern, err := validator.Pattern("name", "^[a-z]+$")
	if err != nil {
		t.Fatalf("Pattern() = %v, want nil", err)
	}
	return []validator.Metadata{
		validator.Length[string]("name", 3, 64).Metadata(),
		pattern.Metadata(),
		validator.Range[string]("role", "a", "z").Metadata(),
	}
}

// createUserDescriptor is the record the golden file pins.
func createUserDescriptor(t *testing.T) descriptor.Descriptor {
	t.Helper()
	id, err := contracts.NewQualifiedID("validator", "create-user")
	if err != nil {
		t.Fatalf("NewQualifiedID() = %v, want nil", err)
	}
	source := contracts.SourceSpan{
		File:        "internal/user/schema.go",
		StartLine:   12,
		StartColumn: 3,
		EndLine:     27,
		EndColumn:   4,
	}
	return descriptor.New(id, source, descriptor.EvidenceVerifiedStatic, createUserMetadata(t))
}

func TestCurrentSchemaVersion(t *testing.T) {
	got := descriptor.CurrentSchemaVersion()
	if got.String() != "1.0.0" {
		t.Fatalf("CurrentSchemaVersion() = %s, want 1.0.0", got)
	}
	if !descriptor.CurrentSchemaVersion().Accepts(got) {
		t.Fatal("CurrentSchemaVersion() does not accept itself")
	}
}

// TestNodeKindValidator pins the literal intelligence declares as NodeValidator
// in ../intelligence/docs/adr/0001-public-contract.md and its probe.
func TestNodeKindValidator(t *testing.T) {
	if descriptor.NodeKindValidator != "validator" {
		t.Fatalf("NodeKindValidator = %q, want validator", descriptor.NodeKindValidator)
	}
}

func TestDescriptorJSONMatchesGolden(t *testing.T) {
	data, err := createUserDescriptor(t).JSON()
	if err != nil {
		t.Fatalf("JSON() = %v, want nil", err)
	}

	if *update {
		if mkErr := os.MkdirAll(filepath.Dir(goldenPath), 0o755); mkErr != nil {
			t.Fatalf("MkdirAll() = %v", mkErr)
		}
		if writeErr := os.WriteFile(goldenPath, data, 0o644); writeErr != nil {
			t.Fatalf("WriteFile() = %v", writeErr)
		}
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) = %v; run go test ./descriptor -update", goldenPath, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("JSON() does not match %s:\n got: %s\nwant: %s", goldenPath, data, want)
	}
}

func TestDescriptorJSONIsByteStable(t *testing.T) {
	record := createUserDescriptor(t)
	first, err := record.JSON()
	if err != nil {
		t.Fatalf("first JSON() = %v", err)
	}
	second, err := record.JSON()
	if err != nil {
		t.Fatalf("second JSON() = %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("JSON() differs between runs:\nfirst:  %s\nsecond: %s", first, second)
	}
}

func TestDescriptorValidateRejectsMalformedRecords(t *testing.T) {
	valid := createUserDescriptor(t)
	cases := map[string]func(*descriptor.Descriptor){
		"zero schema version": func(d *descriptor.Descriptor) {
			d.SchemaVersion = contracts.SchemaVersion{}
		},
		"zero identifier": func(d *descriptor.Descriptor) { d.ID = contracts.QualifiedID{} },
		"wrong kind":      func(d *descriptor.Descriptor) { d.Kind = "schema" },
		"no source file":  func(d *descriptor.Descriptor) { d.Source = contracts.SourceSpan{} },
		"observed runtime": func(d *descriptor.Descriptor) {
			d.Evidence = descriptor.Evidence("observed runtime")
		},
		"constraint without a rule": func(d *descriptor.Descriptor) {
			d.Constraints[0].Rule = ""
		},
		"constraint without a group": func(d *descriptor.Descriptor) {
			d.Constraints[0].Groups = nil
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			record := valid
			record.Constraints = append([]descriptor.Constraint(nil), valid.Constraints...)
			mutate(&record)
			err := record.Validate()
			if err == nil {
				t.Fatal("Validate() = nil, want an error")
			}
			if !errors.Is(err, descriptor.ErrInvalid) {
				t.Fatalf("Validate() = %v, want descriptor.ErrInvalid", err)
			}
		})
	}
}
