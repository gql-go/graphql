package graphql

import (
	"errors"
	"testing"
)

// A refusal recorded while the fields are being defined is not cleared when
// the definition is recorded, here or on later reads.
func TestFieldsCache_DerivedErrorDuringDefinition(t *testing.T) {
	refused := errors.New("refused")
	object := NewObject(ObjectConfig{Name: "Refused", Fields: Fields{"a": {Type: String}}})
	object.fields.get(object.typeConfig.Fields, &object.err, &object.derivedErr, func(config interface{}) (FieldDefinitionMap, error, bool) {
		fields, err := defineFieldMap(object, configuredFields(config))
		object.setDerivedError(refused)
		return fields, err, true
	})
	object.Fields()
	if object.Error() != refused {
		t.Errorf("object error %v", object.Error())
	}
	input := NewInputObject(InputObjectConfig{Name: "RefusedInput", Fields: InputObjectConfigFieldMap{"a": {Type: String}}})
	input.fields.get(input.typeConfig.Fields, &input.err, &input.derivedErr, func(config interface{}) (InputObjectFieldMap, error, bool) {
		input.setDerivedError(refused)
		return input.defineFieldMap(config)
	})
	input.Fields()
	if input.Error() != refused {
		t.Errorf("input error %v", input.Error())
	}
}
