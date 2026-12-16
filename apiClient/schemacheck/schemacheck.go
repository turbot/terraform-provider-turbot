// Package schemacheck compares a request the provider sends to Guardrails with the server's GraphQL schema, with no
// server and no credentials. It is used by the unit tests only: nothing the provider ships imports it, so the
// GraphQL library it uses is not part of the released provider (see TestReleasedProviderDoesNotImportTheChecker).
//
// The schema is apiClient/testdata/provider.graphql. It holds the types, fields, arguments and inputs the provider
// uses, cut down from the Guardrails schema. A change that needs something it lacks adds that definition in the same
// pull request, copied from the Guardrails schema or the issue that asks for it; never add a definition only to make
// a check pass.
package schemacheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
)

// SchemaFile is the path of the schema the requests are checked against.
func SchemaFile() string {
	_, here, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(here), "..", "testdata", "provider.graphql")
}

var (
	loadOnce  sync.Once
	loaded    *ast.Schema
	loadError error
)

// Schema is the parsed schema, loaded once.
func Schema() (*ast.Schema, error) {
	loadOnce.Do(func() {
		source, err := os.ReadFile(SchemaFile())
		if err != nil {
			loadError = fmt.Errorf("reading the schema: %w", err)
			return
		}
		loaded, loadError = gqlparser.LoadSchema(&ast.Source{Name: "provider.graphql", Input: string(source)})
		if loadError != nil {
			loadError = fmt.Errorf("loading apiClient/testdata/provider.graphql: %w", loadError)
		}
	})
	return loaded, loadError
}

// Check compares one request with the schema: the document (a field, an argument or a type the schema does not have,
// a variable of the wrong type) and the variables sent with it (a wrong type, a missing required input, an input the
// schema does not know). It returns nil for a request the server would take, else an error that names the request
// and every problem found.
func Check(query string, variables map[string]interface{}) error {
	schema, err := Schema()
	if err != nil {
		return err
	}
	document, parseErrors := gqlparser.LoadQuery(schema, query)
	if len(parseErrors) > 0 {
		return refused(name(query), parseErrors)
	}
	var problems gqlerror.List
	for _, operation := range document.Operations {
		if _, err := validator.VariableValues(schema, operation, variables); err != nil {
			var list gqlerror.List
			var single *gqlerror.Error
			switch {
			case errors.As(err, &list):
				problems = append(problems, list...)
			case errors.As(err, &single):
				problems = append(problems, single)
			default:
				problems = append(problems, gqlerror.Errorf("%s", err))
			}
		}
	}
	if len(problems) > 0 {
		return refused(name(query), problems)
	}
	return nil
}

// name is how a message calls the request: its operation name, else its first line.
func name(query string) string {
	if document, err := parser.ParseQuery(&ast.Source{Name: "request", Input: query}); err == nil {
		for _, operation := range document.Operations {
			if operation.Name != "" {
				return string(operation.Operation) + " " + operation.Name
			}
		}
	}
	first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(query), "\n", 2)[0])
	if len(first) > 60 {
		first = first[:60] + "..."
	}
	return first
}

func refused(request string, problems gqlerror.List) error {
	var lines []string
	for _, problem := range problems {
		lines = append(lines, "  - "+describe(problem))
	}
	return fmt.Errorf("the schema refuses the request %q:\n%s", request, strings.Join(lines, "\n"))
}

// describe is one problem: what is wrong, and where in the document (a line) or in the variables (a path such as
// input.poolId).
func describe(problem *gqlerror.Error) string {
	message := problem.Message
	if len(problem.Path) > 0 {
		var parts []string
		for _, part := range problem.Path {
			parts = append(parts, fmt.Sprint(part))
		}
		message = strings.Join(parts, ".") + ": " + message
	}
	if len(problem.Locations) > 0 {
		message += fmt.Sprintf(" (line %d)", problem.Locations[0].Line)
	}
	return message
}

// Failer is the part of a test, *testing.T or *testing.B, that Handler needs.
type Failer interface {
	Helper()
	Errorf(format string, args ...interface{})
}

// Handler wraps a fake server's handler so that it refuses what the schema refuses. A request the schema refuses
// fails the test, and is answered with the error a server gives, so the code under test sees a refusal too.
func Handler(t Failer, next http.Handler) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("the fake server could not read a request: %s", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var request struct {
			Query     string                 `json:"query"`
			Variables map[string]interface{} `json:"variables"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Errorf("the fake server was sent a body that is not a GraphQL request: %s", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := Check(request.Query, request.Variables); err != nil {
			t.Errorf("%s", err)
			message, _ := json.Marshal(err.Error())
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":null,"errors":[{"message":%s}]}`, message)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MinimalVariables makes variables a server would take for a document: for each variable it declares, a value of its
// type, with an input object holding only its required fields. A test that has no real input to send with a document
// uses it to check the document alone.
func MinimalVariables(query string) (map[string]interface{}, error) {
	schema, err := Schema()
	if err != nil {
		return nil, err
	}
	document, parseErrors := gqlparser.LoadQuery(schema, query)
	if len(parseErrors) > 0 {
		return nil, refused(name(query), parseErrors)
	}
	variables := map[string]interface{}{}
	for _, operation := range document.Operations {
		for _, definition := range operation.VariableDefinitions {
			variables[definition.Variable] = sampleValue(schema, definition.Type)
		}
	}
	return variables, nil
}

func sampleValue(schema *ast.Schema, typ *ast.Type) interface{} {
	if typ.Elem != nil {
		return []interface{}{sampleValue(schema, typ.Elem)}
	}
	definition := schema.Types[typ.NamedType]
	switch definition.Kind {
	case ast.Enum:
		return definition.EnumValues[0].Name
	case ast.InputObject:
		object := map[string]interface{}{}
		for _, field := range definition.Fields {
			if field.Type.NonNull && field.DefaultValue == nil {
				object[field.Name] = sampleValue(schema, field.Type)
			}
		}
		return object
	}
	switch typ.NamedType {
	case "Int":
		return 1
	case "Float":
		return 1.5
	case "Boolean":
		return true
	}
	return "x" // ID, String, and a scalar the schema leaves open (JSON, Scalar)
}
