package graphql

// TypedEnumValue is a value of a TypedEnum. Value is used as it is, a zero
// value such as 0 or "" included; only a nil interface stands for the name of
// the value, as in EnumValueConfig, whose other fields these are.
type TypedEnumValue[T comparable] struct {
	Value             T
	DeprecationReason string
	Description       string
	Metadata          Metadata
}

// TypedEnumConfig configures a TypedEnum whose values all have the Go type T.
// Values maps each name to its value; the other fields are those of
// EnumConfig.
type TypedEnumConfig[T comparable] struct {
	Name        string
	Values      map[string]TypedEnumValue[T]
	Description string
	Metadata    Metadata
}

// TypedEnum returns an Enum whose values are all of the Go type T, so that a
// value of another type does not compile. It is otherwise the Enum that
// NewEnum returns for the same names and values.
func TypedEnum[T comparable](config TypedEnumConfig[T]) *Enum {
	values := make(EnumValueConfigMap, len(config.Values))
	for name, value := range config.Values {
		values[name] = &EnumValueConfig{
			Value:             value.Value,
			DeprecationReason: value.DeprecationReason,
			Description:       value.Description,
			Metadata:          value.Metadata,
		}
	}
	return NewEnum(EnumConfig{
		Name:        config.Name,
		Values:      values,
		Description: config.Description,
		Metadata:    config.Metadata,
	})
}
