package synapseadmin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// PageToken is an opaque pagination token. Synapse returns next_token as a
// string on some endpoints and as a number on others; PageToken accepts both.
// The zero value means there are no more pages.
type PageToken string

// UnmarshalJSON accepts a JSON string, number or null.
func (t *PageToken) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*t = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = PageToken(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("synapseadmin: page token: %w", err)
	}
	*t = PageToken(n.String())
	return nil
}

// Nullable is a field in an update request that can be left alone, set to a
// value, or cleared with JSON null. The zero value leaves the field alone.
type Nullable[T any] struct {
	set   bool
	null  bool
	value T
}

// Value returns a Nullable that sets the field to v.
func Value[T any](v T) Nullable[T] { return Nullable[T]{set: true, value: v} }

// Null returns a Nullable that sends JSON null for the field.
func Null[T any]() Nullable[T] { return Nullable[T]{set: true, null: true} }

// IsSet reports whether the field will be sent.
func (n Nullable[T]) IsSet() bool { return n.set }

func (n Nullable[T]) put(m map[string]any, key string) {
	if !n.set {
		return
	}
	if n.null {
		m[key] = nil
		return
	}
	m[key] = n.value
}

func boolStr(b bool) string { return strconv.FormatBool(b) }

// flexBool decodes a flag that Synapse may send as a JSON boolean or as 0/1
// straight from the database (SQLite does this for some media columns).
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch string(data) {
	case "true":
		*b = true
		return nil
	case "false", "null":
		*b = false
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("synapseadmin: flag: %w", err)
	}
	f, err := n.Float64()
	if err != nil {
		return fmt.Errorf("synapseadmin: flag: %w", err)
	}
	*b = f != 0
	return nil
}
