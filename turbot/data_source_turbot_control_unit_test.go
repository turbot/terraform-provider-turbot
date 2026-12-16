package turbot

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/stretchr/testify/assert"
)

const controlAnswer = `{"data":{"control":{"type":{"uri":"tmod:@turbot/turbot#/control/types/controlInstalled"},"state":"ok",` +
	`"reason":"installed","details":null,"mute":null,"turbot":{"id":"300500","resourceId":"178806515411691"}}}}`

// The data source reads a control by its id or by its type and resource. Each read goes through a fake that refuses a
// document the schema refuses, so a malformed argument fails the test.
func TestControlDataSourceSendsADocumentTheSchemaTakes(t *testing.T) {
	cases := []struct {
		name   string
		config map[string]interface{}
		want   string
	}{
		{"by id", map[string]interface{}{"id": "300500"}, `control(id: "300500")`},
		{"by type and resource", map[string]interface{}{"type": "tmod:@turbot/turbot#/control/types/controlInstalled", "resource": "178806515411691"},
			`control(uri: "tmod:@turbot/turbot#/control/types/controlInstalled", resourceId: "178806515411691")`},
		// A value with a quote in it stays inside its string.
		{"by an id with a quote in it", map[string]interface{}{"id": `1") { turbot { id } } other: control(id: "2`},
			`control(id: "1\") { turbot { id } } other: control(id: \"2")`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := newFakeGuardrails(t).answerWith(controlAnswer)
			d := schema.TestResourceDataRaw(t, dataSourceTurbotControl().Schema, c.config)

			err := dataSourceTurbotControlRead(d, fake.client())

			assert.NoError(t, err)
			assert.Len(t, fake.calls, 1)
			assert.True(t, strings.Contains(fake.calls[0].Query, c.want), "the document is %s, not %s", fake.calls[0].Query, c.want)
			assert.Equal(t, "300500", d.Id())
			assert.Equal(t, "ok", d.Get("state"))
		})
	}
}
