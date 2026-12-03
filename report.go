package validator

// --- Reports -------------------------------------------------------------

// Report is the result of validating one value: the violations in the order the
// checks produced them, or an empty list when the value passed.
//
// A failed validation is data, not a Go error. Err converts it to one for a
// caller that wants a single error value, while the violations themselves stay
// available for a renderer.
type Report struct {
	Violations Violations
}

// OK reports that the value passed.
func (r Report) OK() bool {
	return len(r.Violations) == 0
}

// Err returns the violations as an error, or nil when the report passed. The
// result works with errors.As for a Violations target.
func (r Report) Err() error {
	if r.OK() {
		return nil
	}
	return r.Violations
}

// ByPath returns the violations whose path is exactly path, in report order.
// Related paths carried by a cross-field violation are not matches: they are
// context on the violation, not separate failures.
func (r Report) ByPath(path FieldPath) Violations {
	var matches Violations
	for _, violation := range r.Violations {
		if violation.Path == path {
			matches = append(matches, violation)
		}
	}
	return matches
}

// Paths returns each failing path once, in first-violation order. A value that
// passed reports no paths.
func (r Report) Paths() []FieldPath {
	var paths []FieldPath
	seen := make(map[FieldPath]struct{}, len(r.Violations))
	for _, violation := range r.Violations {
		if _, ok := seen[violation.Path]; ok {
			continue
		}
		seen[violation.Path] = struct{}{}
		paths = append(paths, violation.Path)
	}
	return paths
}
