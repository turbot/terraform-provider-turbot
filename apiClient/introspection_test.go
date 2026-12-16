package apiClient

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	withResourceTypes    = `{"data":{"type":{"inputFields":[{"name":"title"},{"name":"resourceTypes"}]}}}`
	withoutResourceTypes = `{"data":{"type":{"inputFields":[{"name":"title"},{"name":"accountFilter"}]}}}`
	noSuchInputType      = `{"data":{"type":null}}`
)

func TestInputFieldsAreAskedOncePerType(t *testing.T) {
	var requests int32
	client := typedFilterClient(t, func(string) string {
		atomic.AddInt32(&requests, 1)
		return withResourceTypes
	})

	for i := 0; i < 3; i++ {
		has, err := client.HasInputField("CreateGuardrailInput", "resourceTypes")
		assert.NoError(t, err)
		assert.True(t, has)
	}
	has, err := client.HasInputField("CreateGuardrailInput", "noSuchField")
	assert.NoError(t, err)
	assert.False(t, has)

	assert.Equal(t, int32(1), atomic.LoadInt32(&requests))
}

func TestInputFieldsOfAnotherTypeAreAskedSeparately(t *testing.T) {
	var requests int32
	client := typedFilterClient(t, func(string) string {
		atomic.AddInt32(&requests, 1)
		return withResourceTypes
	})

	_, err := client.InputFields("CreateGuardrailInput")
	assert.NoError(t, err)
	_, err = client.InputFields("UpdateGuardrailInput")
	assert.NoError(t, err)

	assert.Equal(t, int32(2), atomic.LoadInt32(&requests))
}

func TestInputFieldsOfMissingTypeIsEmpty(t *testing.T) {
	client := typedFilterClient(t, func(string) string { return noSuchInputType })

	has, err := client.HasInputField("NoSuchInput", "resourceTypes")

	assert.NoError(t, err)
	assert.False(t, has)
}

func TestInputFieldsFailureIsNotKept(t *testing.T) {
	var requests int32
	client := typedFilterClient(t, func(string) string {
		if atomic.AddInt32(&requests, 1) == 1 {
			return `{"errors":[{"message":"Service Unavailable"}]}`
		}
		return withResourceTypes
	})

	_, err := client.HasInputField("CreateGuardrailInput", "resourceTypes")
	assert.Error(t, err)

	has, err := client.HasInputField("CreateGuardrailInput", "resourceTypes")
	assert.NoError(t, err)
	assert.True(t, has)
}

func TestInputFieldsSendsTheTypeNameAsAVariable(t *testing.T) {
	var body string
	client := typedFilterClient(t, func(request string) string {
		body = request
		return withResourceTypes
	})

	_, err := client.InputFields(`Evil") { x } #`)

	assert.NoError(t, err)
	assert.Contains(t, body, `"variables":{"name":`)
	assert.NotContains(t, strings.Split(body, `"variables"`)[0], "Evil")
}

func guardrailInputsClient(t *testing.T, create, update string) *Client {
	return typedFilterClient(t, func(body string) string {
		if strings.Contains(body, `"UpdateGuardrailInput"`) {
			return update
		}
		return create
	})
}

func TestGuardrailSupportsResourceTypesNeedsBothInputs(t *testing.T) {
	cases := map[string]struct {
		create, update string
		want           bool
	}{
		"both":        {withResourceTypes, withResourceTypes, true},
		"neither":     {withoutResourceTypes, withoutResourceTypes, false},
		"create only": {withResourceTypes, withoutResourceTypes, false},
		"update only": {withoutResourceTypes, withResourceTypes, false},
		"no types":    {noSuchInputType, noSuchInputType, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client := guardrailInputsClient(t, c.create, c.update)

			got, err := client.GuardrailSupportsResourceTypes()

			assert.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestGuardrailSupportsResourceTypesPassesOnTheError(t *testing.T) {
	client := typedFilterClient(t, func(string) string {
		return `{"errors":[{"message":"Forbidden: Insufficient permissions"}]}`
	})

	got, err := client.GuardrailSupportsResourceTypes()

	assert.Error(t, err)
	assert.False(t, got)
}

const guardrailWithData = `{"data":{"guardrail":{"title":"t","type":{"uri":"g","policyTypes":{"items":[]}},"settings":{"items":[]},"turbot":{"id":"1","akas":null,"tags":{}},"data":%s}}}`

// guardrailServer answers a guardrail read with the given body, and records the queries it was sent.
func guardrailServer(t *testing.T, guardrail string, queries *[]string) *Client {
	return typedFilterClient(t, func(body string) string {
		*queries = append(*queries, body)
		return guardrail
	})
}

func TestReadGuardrailReadsResourceTypesFromData(t *testing.T) {
	var queries []string
	client := guardrailServer(t, strings.Replace(guardrailWithData, "%s", `{"resourceTypes":["tmod:@turbot/aws-s3#/resource/types/bucket","tmod:@turbot/aws-kms#/resource/types/key"]}`, 1), &queries)

	guardrail, err := client.ReadGuardrail("1")

	assert.NoError(t, err)
	assert.Equal(t, []string{"tmod:@turbot/aws-kms#/resource/types/key", "tmod:@turbot/aws-s3#/resource/types/bucket"}, guardrail.ResourceTypes())
	// The read selects data and binds the id as a variable. Guardrails 5.61 has data too, so the
	// resource types need no question of the server. The one question is whether to select
	// severity, which a server that cannot answer it, as this one cannot, is read without.
	assert.Len(t, queries, 2)
	assert.Contains(t, queries[0], `"name":"CreateGuardrailInput"`)
	assert.Contains(t, queries[1], `resourceFilterId\n\t\tdata\n`)
	assert.Contains(t, queries[1], `"variables":{"id":"1"}`)
	assert.NotContains(t, queries[1], "__type")
	assert.NotContains(t, queries[1], "severity")
}

func TestReadGuardrailWithNoChosenTypesCoversEveryType(t *testing.T) {
	for name, data := range map[string]string{
		"null data":            `null`,
		"no resourceTypes":     `{}`,
		"null resourceTypes":   `{"resourceTypes":null}`,
		"empty resourceTypes":  `{"resourceTypes":[]}`,
		"other data, no types": `{"other":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			var queries []string
			client := guardrailServer(t, strings.Replace(guardrailWithData, "%s", data, 1), &queries)

			guardrail, err := client.ReadGuardrail("1")

			assert.NoError(t, err)
			assert.Empty(t, guardrail.ResourceTypes())
		})
	}
}

func TestReadGuardrailWithoutDataCoversEveryType(t *testing.T) {
	var queries []string
	client := guardrailServer(t, `{"data":{"guardrail":{"title":"t","type":{"uri":"g","policyTypes":{"items":[]}},"settings":{"items":[]},"turbot":{"id":"1","akas":null,"tags":{}}}}}`, &queries)

	guardrail, err := client.ReadGuardrail("1")

	assert.NoError(t, err)
	assert.Empty(t, guardrail.ResourceTypes())
}
