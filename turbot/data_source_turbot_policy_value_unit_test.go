package turbot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/stretchr/testify/assert"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// policyValueAnswer is what Guardrails answers to a policy value read, with value as the JSON text of the value.
func policyValueAnswer(value string) string {
	return fmt.Sprintf(`{"data":{"policyValue":{"value":%s,"secretValue":%s,"precedence":"REQUIRED","state":"ok",`+
		`"reason":null,"details":null,"setting":{"valueSource":"a template","turbot":{"id":"4001"}},"turbot":{"id":"9001"}}}}`, value, value)
}

// readPolicyValue runs the data source read against a fake Guardrails that answers with the given value.
func readPolicyValue(t *testing.T, value string) (*schema.ResourceData, error) {
	t.Helper()
	fake := newFakeGuardrails(t).answerWith(policyValueAnswer(value))
	d := schema.TestResourceDataRaw(t, dataSourceTurbotPolicyValue().Schema, map[string]interface{}{
		"type":     "tmod:@turbot/aws-s3#/policy/types/bucketVersioning",
		"resource": "arn:aws:s3:::my-test",
	})
	err := dataSourceTurbotPolicyValueRead(d, fake.client())
	assert.Len(t, fake.calls, 1)
	return d, err
}

// Text, true, false and small numbers come back exactly as they did before, and no value is an empty string.
func TestPolicyValueDataSourceReturnsPlainValuesAsBefore(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  string
	}{
		{"text", `"Enforce: Enabled"`, "Enforce: Enabled"},
		{"text with spaces and a quote", `"a b \"c\""`, `a b "c"`},
		{"empty text", `""`, ""},
		{"true", `true`, "true"},
		{"false", `false`, "false"},
		{"small number", `42`, "42"},
		{"negative number", `-7`, "-7"},
		{"zero", `0`, "0"},
		{"fraction", `1.5`, "1.5"},
		{"small fraction", `0.1`, "0.1"},
		{"no value", `null`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := readPolicyValue(t, c.value)

			assert.NoError(t, err)
			assert.Equal(t, c.want, d.Get("value"))
			assert.Equal(t, "9001", d.Id())
			assert.Equal(t, "a template", d.Get("value_source"))
			assert.Equal(t, "REQUIRED", d.Get("precedence"))
			assert.Equal(t, "ok", d.Get("state"))
			assert.Equal(t, "4001", d.Get("setting_id"))
		})
	}
}

// A policy with no value at all (the field missing from the answer) is an empty string too.
func TestPolicyValueDataSourceReturnsAnEmptyStringWhenTheValueIsMissing(t *testing.T) {
	fake := newFakeGuardrails(t).answerWith(`{"data":{"policyValue":{"precedence":"REQUIRED","state":"tbd","setting":null,"turbot":{"id":"9001"}}}}`)
	d := schema.TestResourceDataRaw(t, dataSourceTurbotPolicyValue().Schema, map[string]interface{}{"type": "t", "resource": "r"})

	err := dataSourceTurbotPolicyValueRead(d, fake.client())

	assert.NoError(t, err)
	assert.Equal(t, "", d.Get("value"))
	assert.Equal(t, "tbd", d.Get("state"))
}

// A list or an object is returned as JSON, so jsondecode gives back the same list or object.
func TestPolicyValueDataSourceReturnsAListOrObjectAsJSON(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  cty.Value
	}{
		{"a list with an item holding a space", `["a b","c"]`,
			cty.TupleVal([]cty.Value{cty.StringVal("a b"), cty.StringVal("c")})},
		{"an empty list", `[]`, cty.EmptyTupleVal},
		{"a list of numbers", `[1,12345678901]`,
			cty.TupleVal([]cty.Value{cty.NumberIntVal(1), cty.NumberIntVal(12345678901)})},
		{"an object holding a list", `{"k":["v"]}`,
			cty.ObjectVal(map[string]cty.Value{"k": cty.TupleVal([]cty.Value{cty.StringVal("v")})})},
		{"an object with text, a number and a boolean", `{"name":"a b","count":3,"on":true}`,
			cty.ObjectVal(map[string]cty.Value{"name": cty.StringVal("a b"), "count": cty.NumberIntVal(3), "on": cty.True})},
		{"text with characters HTML escaping would rewrite", `["a<b>&c"]`,
			cty.TupleVal([]cty.Value{cty.StringVal("a<b>&c")})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := readPolicyValue(t, c.value)

			assert.NoError(t, err)
			got, err := stdlib.JSONDecodeFunc.Call([]cty.Value{cty.StringVal(d.Get("value").(string))})
			assert.NoError(t, err)
			assert.True(t, c.want.RawEquals(got), "jsondecode of %q gives %#v, not %#v", d.Get("value"), got, c.want)
		})
	}
	// Written as the policy shows it, with no HTML escapes and no spaces added.
	d, err := readPolicyValue(t, `["a<b>&c","d e"]`)
	assert.NoError(t, err)
	assert.Equal(t, `["a<b>&c","d e"]`, d.Get("value"))
}

// A whole number is written digit for digit, never as 1.2345678901e+10.
func TestPolicyValueDataSourceReturnsAWholeNumberWithAllItsDigits(t *testing.T) {
	cases := []struct{ value, want string }{
		{`12345678901`, "12345678901"},
		{`123456789012345`, "123456789012345"},
		{`-123456789012345`, "-123456789012345"},
		{`1000000`, "1000000"},
		{`10000000000000000000000`, "10000000000000000000000"},
		// written with an exponent or a fraction part, still a whole number
		{`1e3`, "1000"},
		{`5e10`, "50000000000"},
		{`2.0`, "2"},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			d, err := readPolicyValue(t, c.value)

			assert.NoError(t, err)
			assert.Equal(t, c.want, d.Get("value"))
		})
	}
}

// A policy that is not found is an error, and the data source has no id.
func TestPolicyValueDataSourceReportsAPolicyThatIsNotFound(t *testing.T) {
	fake := newFakeGuardrails(t).answerWith(`{"data":null,"errors":[{"message":"Not Found: Resource not found or not accessible"}]}`)
	d := schema.TestResourceDataRaw(t, dataSourceTurbotPolicyValue().Schema, map[string]interface{}{
		"type": "tmod:@turbot/aws-s3#/policy/types/missing", "resource": "arn:aws:s3:::my-test",
	})
	d.SetId("stale")

	err := dataSourceTurbotPolicyValueRead(d, fake.client())

	if assert.Error(t, err) {
		assert.True(t, strings.Contains(err.Error(), "not found"), "the error is %q", err)
	}
	assert.Equal(t, "", d.Id())
}

// What is asked of Guardrails does not change: the same document, with the type and resource as variables.
func TestPolicyValueDataSourceAsksForTheSameThing(t *testing.T) {
	fake := newFakeGuardrails(t).answerWith(policyValueAnswer(`"x"`))
	d := schema.TestResourceDataRaw(t, dataSourceTurbotPolicyValue().Schema, map[string]interface{}{"type": "the-type", "resource": "the-resource"})

	assert.NoError(t, dataSourceTurbotPolicyValueRead(d, fake.client()))

	assert.Len(t, fake.calls, 1)
	assert.Equal(t, "the-type", fake.calls[0].Variables["uri"])
	assert.Equal(t, "the-resource", fake.calls[0].Variables["resourceId"])
	assert.Contains(t, fake.calls[0].Query, "value: secretValue")
}
