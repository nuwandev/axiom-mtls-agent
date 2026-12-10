package config

import "testing"

// A pattern with unbalanced groups must not be able to close the
// ^(?:...)$ wrapper early and leave the value anchored at one end only.
func TestParameter_PatternCannotEscapeTheAnchors(t *testing.T) {
	for _, pattern := range []string{
		`a)|(.*`,     // ^(?:a)|(.*)$ would accept "a; rm -rf /"
		`a)(?m)(?:b`, // ^(?:a)(?m)(?:b)$ would let $ match before a newline
		`[a-z]+)|(x`,
	} {
		p := Parameter{Type: ParameterTypeString, Pattern: pattern}
		if err := p.Validate("v"); err == nil {
			t.Errorf("Validate(%q) = nil, want an invalid-pattern error", pattern)
		}
	}
}
