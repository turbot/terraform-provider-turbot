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

// guardrailServer answers introspection as a server that does (or does not) have resourceTypes, and
// a guardrail read with the given body. It records the guardrail query it was sent.
func guardrailServer(t *testing.T, supported bool, guardrail string, readQuery *string) *Client {
	return typedFilterClient(t, func(body string) string {
		switch {
		case strings.Contains(body, "__type"):
			if supported {
				return withResourceTypes
			}
			return withoutResourceTypes
		default:
			*readQuery = body
			return guardrail
		}
	})
}

func TestReadGuardrailReadsResourceTypesWhereTheServerHasThem(t *testing.T) {
	var query string
	client := guardrailServer(t, true, strings.Replace(guardrailWithData, "%s", `{"resourceTypes":["tmod:@turbot/aws-s3#/resource/types/bucket","tmod:@turbot/aws-kms#/resource/types/key"]}`, 1), &query)

	guardrail, err := client.ReadGuardrail("1")

	assert.NoError(t, err)
	assert.Contains(t, query, `resourceFilterId\n\t\tdata\n`)
	assert.Equal(t, []string{"tmod:@turbot/aws-kms#/resource/types/key", "tmod:@turbot/aws-s3#/resource/types/bucket"}, guardrail.ResourceTypes())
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
			var query string
			client := guardrailServer(t, true, strings.Replace(guardrailWithData, "%s", data, 1), &query)

			guardrail, err := client.ReadGuardrail("1")

			assert.NoError(t, err)
			assert.Empty(t, guardrail.ResourceTypes())
		})
	}
}

func TestReadGuardrailDoesNotAskAnOlderServerForData(t *testing.T) {
	var query string
	client := guardrailServer(t, false, `{"data":{"guardrail":{"title":"t","type":{"uri":"g","policyTypes":{"items":[]}},"settings":{"items":[]},"turbot":{"id":"1","akas":null,"tags":{}}}}}`, &query)

	guardrail, err := client.ReadGuardrail("1")

	assert.NoError(t, err)
	assert.NotContains(t, query, `\n\t\tdata\n`)
	assert.Empty(t, guardrail.ResourceTypes())
}

func TestReadGuardrailFailsWhenTheServerCannotBeAsked(t *testing.T) {
	client := typedFilterClient(t, func(string) string {
		return `{"errors":[{"message":"Forbidden: Insufficient permissions"}]}`
	})

	_, err := client.ReadGuardrail("1")

	assert.Error(t, err)
	assert.False(t, IsGuardrailNotFound(err))
}
