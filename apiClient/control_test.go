package apiClient

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
)

func TestControlIdArgumentNamesTheArgument(t *testing.T) {
	assert.Equal(t, `id: "300500"`, ControlIdArgument("300500"))
	assert.NoError(t, schemacheck.Check(readControlQuery(ControlIdArgument("300500")), nil))
}

// An id with a quote in it stays inside the string, so it cannot add to the document.
func TestControlIdArgumentKeepsAQuoteInsideTheString(t *testing.T) {
	argument := ControlIdArgument(`1") { turbot { id } } other: control(id: "2`)

	assert.Equal(t, `id: "1\") { turbot { id } } other: control(id: \"2"`, argument)
	assert.NoError(t, schemacheck.Check(readControlQuery(argument), nil))
}

func TestControlTypeArgumentNamesTheTypeAndTheResource(t *testing.T) {
	argument := ControlTypeArgument("tmod:@turbot/turbot#/control/types/controlInstalled", "178806515411691")

	assert.Equal(t, `uri: "tmod:@turbot/turbot#/control/types/controlInstalled", resourceId: "178806515411691"`, argument)
	assert.NoError(t, schemacheck.Check(readControlQuery(argument), nil))
}

func TestControlTypeArgumentKeepsAQuoteInsideTheString(t *testing.T) {
	argument := ControlTypeArgument(`x") { turbot { id } } other: control(uri: "y`, `1"`)

	assert.Equal(t, `uri: "x\") { turbot { id } } other: control(uri: \"y", resourceId: "1\""`, argument)
	assert.NoError(t, schemacheck.Check(readControlQuery(argument), nil))
}
