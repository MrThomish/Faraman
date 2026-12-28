// Package jsonc turns JSON with comments into plain JSON.
//
// Kea accepts shell (#), C++ (//) and C (/* */) comments in its configuration,
// as well as trailing commas. Planier uses the same syntax for its own files.
package jsonc

import "errors"

// ErrInclude is returned for the Kea "<?include?>" directive, which this
// package does not follow.
var ErrInclude = errors.New("the file includes another file")

// Strip replaces comments and trailing commas with spaces. Offsets and line
// numbers are preserved so that JSON errors still point at the right place.
func Strip(in []byte) ([]byte, error) {
	out := make([]byte, len(in))
	copy(out, in)
	comma := -1 // position of a comma not yet followed by a value
	blank := func(i int) {
		if out[i] != '\n' && out[i] != '\r' {
			out[i] = ' '
		}
	}
	for i := 0; i < len(out); i++ {
		c := out[i]
		switch {
		case c == '"':
			comma = -1
			for i++; i < len(out) && out[i] != '"'; i++ {
				if out[i] == '\\' {
					i++
				}
			}
		case c == '#', c == '/' && i+1 < len(out) && out[i+1] == '/':
			for ; i < len(out) && out[i] != '\n'; i++ {
				blank(i)
			}
		case c == '/' && i+1 < len(out) && out[i+1] == '*':
			start := i
			for ; i < len(out); i++ {
				if i >= start+3 && out[i] == '/' && in[i-1] == '*' {
					break
				}
				blank(i)
			}
			if i == len(out) {
				return nil, errors.New("comment is never closed")
			}
			blank(i)
		case c == '<' && i+1 < len(out) && out[i+1] == '?':
			return nil, ErrInclude
		case c == ',':
			comma = i
		case c == ']' || c == '}':
			if comma >= 0 {
				out[comma] = ' '
			}
			comma = -1
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		default:
			comma = -1
		}
	}
	return out, nil
}
