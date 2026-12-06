package field

import (
	"reflect"
	"testing"
)

// Omit must not delete keys from the map the caller passed to Attrs.
func TestAttrsOmitDoesNotMutateCallerMap(t *testing.T) {
	for _, tc := range []struct {
		name string
		attr func(m map[string]interface{}) *attrs
	}{
		{"map", func(m map[string]interface{}) *attrs { return Attrs(m) }},
		{"pointer to map", func(m map[string]interface{}) *attrs { return Attrs(&m) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := map[string]interface{}{
				"name": "modi",
				"age":  uint(18),
				"addr": "xian",
			}
			want := map[string]interface{}{
				"name": "modi",
				"age":  uint(18),
				"addr": "xian",
			}

			values := tc.attr(input).Omit(NewString("", "name"), NewInt("", "age")).Values()

			if !reflect.DeepEqual(input, want) {
				t.Errorf("Attrs(...).Omit(...) changed the caller's map: got %v, want %v", input, want)
			}
			wantValues := map[string]interface{}{"addr": "xian"}
			if !reflect.DeepEqual(values, wantValues) {
				t.Errorf("Values() = %v, want %v", values, wantValues)
			}
		})
	}
}
