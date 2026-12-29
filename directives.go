package graphql

import (
	"maps"
	"slices"
)

const (
	// Operations
	DirectiveLocationQuery              = "QUERY"
	DirectiveLocationMutation           = "MUTATION"
	DirectiveLocationSubscription       = "SUBSCRIPTION"
	DirectiveLocationField              = "FIELD"
	DirectiveLocationFragmentDefinition = "FRAGMENT_DEFINITION"
	DirectiveLocationFragmentSpread     = "FRAGMENT_SPREAD"
	DirectiveLocationInlineFragment     = "INLINE_FRAGMENT"
	// DirectiveLocationVariableDefinition is the location of a directive on
	// a variable definition of an operation.
	DirectiveLocationVariableDefinition = "VARIABLE_DEFINITION"

	// Schema Definitions
	DirectiveLocationSchema               = "SCHEMA"
	DirectiveLocationScalar               = "SCALAR"
	DirectiveLocationObject               = "OBJECT"
	DirectiveLocationFieldDefinition      = "FIELD_DEFINITION"
	DirectiveLocationArgumentDefinition   = "ARGUMENT_DEFINITION"
	DirectiveLocationInterface            = "INTERFACE"
	DirectiveLocationUnion                = "UNION"
	DirectiveLocationEnum                 = "ENUM"
	DirectiveLocationEnumValue            = "ENUM_VALUE"
	DirectiveLocationInputObject          = "INPUT_OBJECT"
	DirectiveLocationInputFieldDefinition = "INPUT_FIELD_DEFINITION"
)

// DefaultDeprecationReason Constant string used for default reason for a deprecation.
const DefaultDeprecationReason = "No longer supported"

// SpecifiedRules The full list of specified directives.
var SpecifiedDirectives = []*Directive{
	IncludeDirective,
	SkipDirective,
	DeprecatedDirective,
	SpecifiedByDirective,
	OneOfDirective,
}

// Directive structs are used by the GraphQL runtime as a way of modifying execution
// behavior. Type system creators will usually not create these directly.
type Directive struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Locations   []string    `json:"locations"`
	Args        []*Argument `json:"args"`

	// Metadata is the metadata of the directive's DirectiveConfig.
	Metadata Metadata `json:"-"`

	// IsRepeatable is DirectiveConfig.IsRepeatable.
	IsRepeatable bool `json:"isRepeatable"`

	err error
}

// DirectiveConfig options for creating a new GraphQLDirective
type DirectiveConfig struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Locations   []string            `json:"locations"`
	Args        FieldConfigArgument `json:"args"`

	// Metadata holds values for the application; it is not exposed in
	// introspection.
	Metadata Metadata `json:"-"`

	// IsRepeatable lets the directive appear more than once at a location,
	// as one declared repeatable in SDL; validation otherwise rejects a
	// second use. Introspection reports it in __Directive.isRepeatable.
	IsRepeatable bool `json:"isRepeatable"`
}

func NewDirective(config DirectiveConfig) *Directive {
	dir := &Directive{}

	// Ensure directive is named
	if dir.err = invariant(config.Name != "", "Directive must be named."); dir.err != nil {
		return dir
	}

	// Ensure directive name is valid
	if dir.err = assertValidName(config.Name); dir.err != nil {
		return dir
	}

	// Ensure locations are provided for directive
	if dir.err = invariant(len(config.Locations) > 0, "Must provide locations for directive."); dir.err != nil {
		return dir
	}

	args := []*Argument{}

	// Sorted, so that Args does not depend on map iteration.
	for _, argName := range slices.Sorted(maps.Keys(config.Args)) {
		argConfig := config.Args[argName]
		if dir.err = assertValidName(argName); dir.err != nil {
			return dir
		}
		argType := argConfig.Type
		if isNilValue(argType) {
			// The schema reports an argument without a type.
			argType = nil
		}
		args = append(args, &Argument{
			PrivateName:        argName,
			PrivateDescription: argConfig.Description,
			Type:               argType,
			DefaultValue:       argConfig.DefaultValue,
			hasNullDefault:     argConfig.hasNullDefault,
			Metadata:           argConfig.Metadata,
			DeprecationReason:  argConfig.DeprecationReason,
			sdlDeprecation:     argConfig.sdlDeprecation,
		})
	}

	dir.Name = config.Name
	dir.Description = config.Description
	dir.Locations = config.Locations
	dir.Args = args
	dir.Metadata = config.Metadata
	dir.IsRepeatable = config.IsRepeatable
	return dir
}

// IncludeDirective is used to conditionally include fields or fragments.
var IncludeDirective = NewDirective(DirectiveConfig{
	Name: "include",
	Description: "Directs the executor to include this field or fragment only when " +
		"the `if` argument is true.",
	Locations: []string{
		DirectiveLocationField,
		DirectiveLocationFragmentSpread,
		DirectiveLocationInlineFragment,
	},
	Args: FieldConfigArgument{
		"if": &ArgumentConfig{
			Type:        NewNonNull(Boolean),
			Description: "Included when true.",
		},
	},
})

// SkipDirective Used to conditionally skip (exclude) fields or fragments.
var SkipDirective = NewDirective(DirectiveConfig{
	Name: "skip",
	Description: "Directs the executor to skip this field or fragment when the `if` " +
		"argument is true.",
	Args: FieldConfigArgument{
		"if": &ArgumentConfig{
			Type:        NewNonNull(Boolean),
			Description: "Skipped when true.",
		},
	},
	Locations: []string{
		DirectiveLocationField,
		DirectiveLocationFragmentSpread,
		DirectiveLocationInlineFragment,
	},
})

// SpecifiedByDirective is @specifiedBy, which gives the URL of the
// specification of a custom scalar in SDL. A scalar built in Go code sets
// ScalarConfig.SpecifiedByURL instead.
var SpecifiedByDirective = NewDirective(DirectiveConfig{
	Name:        "specifiedBy",
	Description: "Exposes a URL that specifies the behavior of this scalar.",
	Args: FieldConfigArgument{
		"url": &ArgumentConfig{
			Type:        NewNonNull(String),
			Description: "The URL that specifies the behavior of this scalar.",
		},
	},
	Locations: []string{
		DirectiveLocationScalar,
	},
})

// OneOfDirective is @oneOf, which marks an input object in SDL as a OneOf
// Input Object. An input object built in Go code sets
// InputObjectConfig.IsOneOf instead.
var OneOfDirective = NewDirective(DirectiveConfig{
	Name:        "oneOf",
	Description: "Indicates exactly one field must be supplied and this field must not be `null`.",
	Locations: []string{
		DirectiveLocationInputObject,
	},
})

// DeprecatedDirective  Used to declare element of a GraphQL schema as deprecated.
var DeprecatedDirective = NewDirective(DirectiveConfig{
	Name:        "deprecated",
	Description: "Marks an element of a GraphQL schema as no longer supported.",
	Args: FieldConfigArgument{
		"reason": &ArgumentConfig{
			Type: String,
			Description: "Explains why this element was deprecated, usually also including a " +
				"suggestion for how to access supported similar data. Formatted" +
				"in [Markdown](https://daringfireball.net/projects/markdown/).",
			DefaultValue: DefaultDeprecationReason,
		},
	},
	Locations: []string{
		DirectiveLocationFieldDefinition,
		DirectiveLocationArgumentDefinition,
		DirectiveLocationInputFieldDefinition,
		DirectiveLocationEnumValue,
	},
})
