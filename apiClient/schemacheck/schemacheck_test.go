package schemacheck

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/machinebox/graphql"
	"github.com/stretchr/testify/assert"
)

// stop ends the test when an assertion failed, for a later line that needs what it checked.
func stop(t *testing.T, ok bool) {
	t.Helper()
	if !ok {
		t.FailNow()
	}
}

const createTypedFilter = `mutation CreateTypedFilter($input: CreateTypedFilterInput!) {
	createTypedFilter(input: $input) {
		title
		turbot {
			id
		}
	}
}`

func typedFilterInput(changes map[string]interface{}) map[string]interface{} {
	input := map[string]interface{}{"title": "t", "filter": "f", "type": "Account"}
	for key, value := range changes {
		if value == nil {
			delete(input, key)
		} else {
			input[key] = value
		}
	}
	return map[string]interface{}{"input": input}
}

func TestSchemaFileLoads(t *testing.T) {
	schema, err := Schema()
	stop(t, assert.NoError(t, err))
	assert.NotNil(t, schema.Types["CreateSamlDirectoryInput"])
}

func TestARequestTheServerTakesPasses(t *testing.T) {
	assert.NoError(t, Check(createTypedFilter, typedFilterInput(nil)))
	// A query with no name, introspection and a nullable variable passed a value are taken too.
	assert.NoError(t, Check(`{ __typename }`, nil))
	assert.NoError(t, Check(`query InputFields($name: String!) { type: __type(name: $name) { inputFields { name } } }`,
		map[string]interface{}{"name": "CreateGuardrailInput"}))
}

// Each of these is a request the provider could be made to send by a typing slip. The message names the request and says
// what is wrong, and where.
func TestARequestTheServerRefusesFailsAndSaysWhy(t *testing.T) {
	misspelledField := strings.Replace(createTypedFilter, "title\n", "titel\n", 1)
	missingType := strings.Replace(createTypedFilter, "CreateTypedFilterInput!", "CreateTypedFilterInputs!", 1)
	wrongArgument := strings.Replace(createTypedFilter, "createTypedFilter(input: $input)", "createTypedFilter(inputs: $input)", 1)
	unknownMutation := strings.Replace(createTypedFilter, "createTypedFilter(", "createTypedFilters(", 1)

	cases := []struct {
		name      string
		query     string
		variables map[string]interface{}
		wants     []string
	}{
		{"a misspelled field", misspelledField, typedFilterInput(nil), []string{`mutation CreateTypedFilter`, `Cannot query field "titel" on type "TypedFilter"`}},
		{"a mutation the server does not have", unknownMutation, typedFilterInput(nil), []string{`mutation CreateTypedFilter`, `createTypedFilters`}},
		{"an argument the field does not take", wrongArgument, typedFilterInput(nil), []string{`mutation CreateTypedFilter`, `inputs`}},
		{"an input type the server does not have", missingType, typedFilterInput(nil), []string{`mutation CreateTypedFilter`, `CreateTypedFilterInputs`}},
		{"an input the server does not know", createTypedFilter, typedFilterInput(map[string]interface{}{"poolId": "pool-1"}),
			[]string{`mutation CreateTypedFilter`, `input.poolId`, `unknown field`}},
		{"a value of the wrong type", createTypedFilter, typedFilterInput(map[string]interface{}{"title": 5}),
			[]string{`mutation CreateTypedFilter`, `input.title`, `cannot use int as String`}},
		{"a value that is not one of an enum's", createTypedFilter, typedFilterInput(map[string]interface{}{"type": "Nowhere"}),
			[]string{`mutation CreateTypedFilter`, `input.type`, `Nowhere is not a valid TypedFilterType`}},
		{"a missing required input", createTypedFilter, typedFilterInput(map[string]interface{}{"title": nil}),
			[]string{`mutation CreateTypedFilter`, `input.title`, `must be defined`}},
		{"a missing required variable", createTypedFilter, nil, []string{`mutation CreateTypedFilter`, `input`, `must be defined`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Check(c.query, c.variables)
			stop(t, assert.Error(t, err))
			for _, want := range c.wants {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

// A request that is not a GraphQL document at all is named by its first line.
func TestADocumentThatDoesNotParseIsNamed(t *testing.T) {
	err := Check("query {\n  resource(id: 1", nil)
	stop(t, assert.Error(t, err))
	assert.Contains(t, err.Error(), `"query {"`)
}

func TestMinimalVariablesFitTheDocument(t *testing.T) {
	variables, err := MinimalVariables(createTypedFilter)
	stop(t, assert.NoError(t, err))
	assert.Equal(t, map[string]interface{}{"input": map[string]interface{}{"title": "x", "filter": "x", "type": "Account"}}, variables)
	assert.NoError(t, Check(createTypedFilter, variables))

	_, err = MinimalVariables(strings.Replace(createTypedFilter, "titel", "title", 1) + " {")
	assert.Error(t, err, "a document that does not parse has no variables")
}

type recordedFailures struct{ messages []string }

func (r *recordedFailures) Helper() {}
func (r *recordedFailures) Errorf(format string, args ...interface{}) {
	r.messages = append(r.messages, fmt.Sprintf(format, args...))
}

// A fake server behind Handler takes what the schema takes, and refuses the rest: the test fails, and the code under test
// is answered with an error as a server would.
func TestHandlerRefusesWhatTheSchemaRefuses(t *testing.T) {
	reached := 0
	failures := &recordedFailures{}
	server := httptest.NewServer(Handler(failures, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"createTypedFilter":{"title":"t","turbot":{"id":"1"}}}}`)
	})))
	defer server.Close()
	client := graphql.NewClient(server.URL)

	run := func(input map[string]interface{}) error {
		request := graphql.NewRequest(createTypedFilter)
		request.Var("input", input)
		var response map[string]interface{}
		return client.Run(context.Background(), request, &response)
	}

	assert.NoError(t, run(map[string]interface{}{"title": "t", "filter": "f", "type": "Account"}))
	assert.Equal(t, 1, reached)
	assert.Empty(t, failures.messages, "a request the schema takes does not fail the test")

	err := run(map[string]interface{}{"title": "t", "filter": "f", "type": "Account", "poolId": "p"})
	stop(t, assert.Error(t, err))
	assert.Contains(t, err.Error(), "input.poolId")
	assert.Equal(t, 1, reached, "a request the schema refuses never reaches the fake")
	stop(t, assert.Len(t, failures.messages, 1, "a request the schema refuses fails the test"))
	assert.Contains(t, failures.messages[0], "mutation CreateTypedFilter")
}

// The GraphQL library is for the tests: the released provider, built from main.go, must not link it nor this package.
func TestReleasedProviderDoesNotImportTheChecker(t *testing.T) {
	_, here, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(here), "..", "..")
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	command := exec.Command(goTool, "list", "-deps", "-f", "{{.ImportPath}}", ".")
	command.Dir = root
	out, err := command.CombinedOutput()
	stop(t, assert.NoError(t, err, string(out)))
	assert.Contains(t, string(out), "github.com/turbot/terraform-provider-turbot/turbot", "the list is of the provider's dependencies")
	for _, path := range strings.Fields(string(out)) {
		assert.NotContains(t, path, "gqlparser", "the released provider links a test-only library")
		assert.NotContains(t, path, "schemacheck", "the released provider links the test-only checker")
	}
}
