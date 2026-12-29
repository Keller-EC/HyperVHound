package wmi

// Object is one row of a WMI answer, keyed by property name. A null property
// is present with a nil value.
//
// The getters return ok=false when the property is missing, null or has
// another type, so callers can tell "false" from "unknown".
type Object map[string]any

// String returns a string property.
func (o Object) String(name string) (value string, ok bool) {
	value, ok = o[name].(string)
	return value, ok
}

// Bool returns a boolean property.
func (o Object) Bool(name string) (value, ok bool) {
	value, ok = o[name].(bool)
	return value, ok
}

// Strings returns a string array property.
func (o Object) Strings(name string) (value []string, ok bool) {
	value, ok = o[name].([]string)
	return value, ok
}

// Int returns an integer property of any CIM integer type.
func (o Object) Int(name string) (value int64, ok bool) {
	switch v := o[name].(type) {
	case uint8:
		return int64(v), true
	case int8:
		return int64(v), true
	case uint16:
		return int64(v), true
	case int16:
		return int64(v), true
	case uint32:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	}
	return 0, false
}
