package pdf

// Name is a PDF name object (e.g., /Type).
type Name string

// Ref is an indirect object reference (e.g., 5 0 R).
type Ref struct{ Num, Gen int }

// Dict is a PDF dictionary.
type Dict map[Name]any

// Array is a PDF array.
type Array []any

// Stream is a PDF stream object (dictionary + decoded bytes; an image's are left
// as the file holds them).
// Raw holds the original pre-filter bytes when available, so callers (e.g. merge)
// can re-emit the stream verbatim with its source Filter/DecodeParms. A stream
// that cannot be decoded has Raw and err, and no Data.
type Stream struct {
	Dict Dict
	Data []byte
	Raw  []byte
	err  error
}

// Name returns the value at key as a PDF name.
func (d Dict) Name(key Name) (Name, bool) {
	v, ok := d[key]
	if !ok {
		return "", false
	}
	n, ok := v.(Name)
	return n, ok
}

// Dict returns the value at key as a dictionary.
func (d Dict) Dict(key Name) (Dict, bool) {
	v, ok := d[key]
	if !ok {
		return nil, false
	}
	dd, ok := v.(Dict)
	return dd, ok
}

// Array returns the value at key as an array.
func (d Dict) Array(key Name) (Array, bool) {
	v, ok := d[key]
	if !ok {
		return nil, false
	}
	a, ok := v.(Array)
	return a, ok
}

// Ref returns the value at key as an indirect reference.
func (d Dict) Ref(key Name) (Ref, bool) {
	v, ok := d[key]
	if !ok {
		return Ref{}, false
	}
	r, ok := v.(Ref)
	return r, ok
}

// Int returns the value at key as an int, converting from float64 if needed.
func (d Dict) Int(key Name) (int, bool) {
	return toInt(d[key])
}

// Float returns the value at key as a float64, converting from int if needed.
func (d Dict) Float(key Name) (float64, bool) {
	return toFloat(d[key])
}

// String returns the value at key as a string.
func (d Dict) String(key Name) (string, bool) {
	v, ok := d[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// Stream returns the value at key as a stream.
func (d Dict) Stream(key Name) (*Stream, bool) {
	v, ok := d[key]
	if !ok {
		return nil, false
	}
	s, ok := v.(*Stream)
	return s, ok
}

// toFloat reports v as a float64. ok is false when v is not a number, which
// lets callers keep a spec-mandated default instead of taking a zero.
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// toInt reports v as an int, under the same contract as toFloat.
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	}
	return 0, false
}

func asFloat(v any) float64 {
	f, _ := toFloat(v)
	return f
}

func asInt(v any) int {
	n, _ := toInt(v)
	return n
}

// matMul6 multiplies two 6-element affine matrices [a b c d e f].
// Represents: [a b 0; c d 0; e f 1] (PDF row-major convention).
func matMul6(a, b [6]float64) [6]float64 {
	return [6]float64{
		a[0]*b[0] + a[1]*b[2],
		a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2],
		a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4],
		a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

// translateMatrix returns a translation matrix for (tx, ty).
func translateMatrix(tx, ty float64) [6]float64 {
	return [6]float64{1, 0, 0, 1, tx, ty}
}
