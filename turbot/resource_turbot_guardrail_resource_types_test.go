package turbot

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

const (
	testBucketType = "tmod:@turbot/aws-s3#/resource/types/bucket"
	testKeyType    = "tmod:@turbot/aws-kms#/resource/types/key"
)

// testGuardrailServer is a Guardrails API that does, or does not, have resourceTypes on its
// guardrail inputs. It records each request, and answers a guardrail read with the given guardrail
// `data`.
type testGuardrailServer struct {
	mu        sync.Mutex
	supported bool
	data      string
	requests  []testGuardrailRequest
}

type testGuardrailRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables"`
}

// client is a client of the shared fake server (fake_guardrails_test.go), which gives each request to answer first.
func (s *testGuardrailServer) client(t *testing.T) *apiClient.Client {
	t.Helper()
	return newFakeGuardrails(t).answerBy(func(call fakeCall) (string, bool) {
		request := testGuardrailRequest{Query: call.Query, Variables: call.Variables}
		s.mu.Lock()
		s.requests = append(s.requests, request)
		s.mu.Unlock()
		return s.answer(request), true
	}).client()
}

func (s *testGuardrailServer) answer(request testGuardrailRequest) string {
	switch {
	case strings.Contains(request.Query, "__type"):
		if s.supported {
			return `{"data":{"type":{"inputFields":[{"name":"title"},{"name":"resourceTypes"}]}}}`
		}
		return `{"data":{"type":{"inputFields":[{"name":"title"}]}}}`
	case strings.Contains(request.Query, "createGuardrail"):
		return `{"data":{"guardrail":{"turbot":{"id":"401101108545745"}}}}`
	case strings.Contains(request.Query, "deleteGuardrail"):
		return `{"data":{"guardrail":{"turbot":{"id":"401101108545745"}}}}`
	case strings.Contains(request.Query, "updateGuardrail"):
		return `{"data":{"guardrail":{"turbot":{"id":"401101108545745"}}}}`
	case strings.Contains(request.Query, "guardrailType("):
		return `{"data":{"guardrailType":{"uri":"` + testGuardrailEncryptionType + `","policyTypes":{"items":[]}}}}`
	}
	data := s.data
	if data == "" {
		data = "null"
	}
	return `{"data":{"guardrail":{"title":"tf-acc-unit","accountFilter":"title:tf-acc-no-such-account","resourceFilter":"$.Name:tf-acc-no-such-bucket",` +
		`"type":{"uri":"` + testGuardrailEncryptionType + `","policyTypes":{"items":[]}},` +
		`"settings":{"items":[{"type":{"uri":"tmod:@turbot/aws-s3#/policy/types/bucketEncryptionAtRestGuardrailMode"},"value":"Check","valueSource":"Check\n","isCalculated":false,"template":null,"templateInput":null}]},` +
		`"turbot":{"id":"401101108545745","akas":null,"tags":{}},"data":` + data + `}}}`
}

// sent is the input of the one request that ran the mutation, or nil.
func (s *testGuardrailServer) sent(mutation string) map[string]interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, request := range s.requests {
		if strings.Contains(request.Query, mutation) {
			input, _ := request.Variables["input"].(map[string]interface{})
			return input
		}
	}
	return nil
}

var mutationName = regexp.MustCompile(`^\s*mutation (\w+)`)

// mutations is the operation name of each write the server was sent, in order.
func (s *testGuardrailServer) mutations() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for _, request := range s.requests {
		if match := mutationName.FindStringSubmatch(request.Query); match != nil {
			names = append(names, match[1])
		}
	}
	return names
}

// requireOwnMutations fails when the guardrail was written any way but through its own mutations:
// the generic resource mutations are not used for this type, on any path.
func (s *testGuardrailServer) requireOwnMutations(t *testing.T, want ...string) {
	t.Helper()
	s.mu.Lock()
	for _, request := range s.requests {
		for _, generic := range []string{"createResource", "updateResource", "putResource", "deleteResource"} {
			if strings.Contains(request.Query, generic) {
				s.mu.Unlock()
				t.Fatalf("the guardrail was written with %s", generic)
			}
		}
	}
	s.mu.Unlock()
	if got := s.mutations(); !reflect.DeepEqual(got, want) {
		t.Fatalf("writes sent %v, want %v", got, want)
	}
}

// queryVariables is the variables of the one request whose query contains operation.
func (s *testGuardrailServer) queryVariables(operation string) map[string]interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, request := range s.requests {
		if strings.Contains(request.Query, operation) {
			return request.Variables
		}
	}
	return nil
}

func (s *testGuardrailServer) introspections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, request := range s.requests {
		if strings.Contains(request.Query, "__type") {
			count++
		}
	}
	return count
}

func rawResourceTypes(types ...string) map[string]interface{} {
	list := make([]interface{}, 0, len(types))
	for _, uri := range types {
		list = append(list, uri)
	}
	return map[string]interface{}{"resource_types": list}
}

func TestGuardrailCreateInputSendsResourceTypesSorted(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, testGuardrailRaw(rawResourceTypes(testKeyType, testBucketType)))

	input, err := guardrailCreateInput(d, testGuardrailEncryptionTypeDefinition())

	if err != nil {
		t.Fatal(err)
	}
	// Sorted by URI: kms before s3.
	want := []interface{}{testKeyType, testBucketType}
	if got := input["resourceTypes"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want the two types sorted: %#v", got, want)
	}
}

func TestGuardrailCreateInputWithoutResourceTypesSendsNone(t *testing.T) {
	for name, raw := range map[string]map[string]interface{}{"left out": testGuardrailRaw(nil), "empty": testGuardrailRaw(rawResourceTypes())} {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, raw)

			input, err := guardrailCreateInput(d, testGuardrailEncryptionTypeDefinition())

			if err != nil {
				t.Fatal(err)
			}
			if _, ok := input["resourceTypes"]; ok {
				t.Fatalf("no resourceTypes belongs in a create that chose none, got %#v", input["resourceTypes"])
			}
		})
	}
}

func TestGuardrailUpdateInputSendsTheNewResourceTypes(t *testing.T) {
	d := testGuardrailUpdateData(t, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)), testGuardrailRaw(rawResourceTypes(testKeyType)))

	input, err := guardrailUpdateInput(d, nil)

	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"id": "401101108545745", "resourceTypes": []interface{}{testKeyType}}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("got %#v, want %#v", input, want)
	}
}

// Left out of an update, resourceTypes changes nothing, so removing the argument must send an empty
// list to go back to every type.
func TestGuardrailUpdateInputRemovedResourceTypesSendsAnEmptyList(t *testing.T) {
	d := testGuardrailUpdateData(t, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)), testGuardrailRaw(nil))

	input, err := guardrailUpdateInput(d, nil)

	if err != nil {
		t.Fatal(err)
	}
	got, ok := input["resourceTypes"]
	if !ok {
		t.Fatalf("removing resource_types must send resourceTypes, got %#v", input)
	}
	body, _ := json.Marshal(got)
	if string(body) != "[]" {
		t.Fatalf("resourceTypes must be sent as [], not %s", body)
	}
}

func TestGuardrailUpdateInputSetsResourceTypesOnAGuardrailThatHadNone(t *testing.T) {
	d := testGuardrailUpdateData(t, testGuardrailRaw(nil), testGuardrailRaw(rawResourceTypes(testBucketType)))

	input, err := guardrailUpdateInput(d, nil)

	if err != nil {
		t.Fatal(err)
	}
	if got := input["resourceTypes"]; !reflect.DeepEqual(got, []interface{}{testBucketType}) {
		t.Fatalf("got %#v", got)
	}
}

func TestGuardrailUpdateInputLeavesResourceTypesAloneWhenUnchanged(t *testing.T) {
	// A different order is the same set.
	oldRaw := testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType))
	newRaw := testGuardrailRaw(rawResourceTypes(testKeyType, testBucketType))
	newRaw["title"] = "renamed"
	d := testGuardrailUpdateData(t, oldRaw, newRaw)

	input, err := guardrailUpdateInput(d, nil)

	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"id": "401101108545745", "title": "renamed"}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("got %#v, want %#v", input, want)
	}
}

func TestGuardrailPlanShowsNoChangeForTheSameTypesInAnotherOrder(t *testing.T) {
	r := resourceTurbotGuardrail()
	old := schema.TestResourceDataRaw(t, r.Schema, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)))
	old.SetId("401101108545745")

	diff, err := r.Diff(old.State(), terraform.NewResourceConfigRaw(testGuardrailRaw(rawResourceTypes(testKeyType, testBucketType))), nil)

	if err != nil {
		t.Fatal(err)
	}
	if diff != nil && !diff.Empty() {
		t.Fatalf("the same set in another order is no change, got %v", diff)
	}
}

func TestGuardrailPlanUpdatesResourceTypesInPlace(t *testing.T) {
	r := resourceTurbotGuardrail()
	old := schema.TestResourceDataRaw(t, r.Schema, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)))
	old.SetId("401101108545745")

	for name, newRaw := range map[string]map[string]interface{}{
		"changed": testGuardrailRaw(rawResourceTypes(testKeyType)),
		"removed": testGuardrailRaw(nil),
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := r.Diff(old.State(), terraform.NewResourceConfigRaw(newRaw), nil)

			if err != nil {
				t.Fatal(err)
			}
			if diff == nil || diff.Empty() {
				t.Fatal("expected a change")
			}
			if diff.RequiresNew() {
				t.Fatalf("a change to resource_types updates in place, got a replacement: %v", diff)
			}
		})
	}
}

func TestGuardrailResourceTypesAreValidated(t *testing.T) {
	var many []string
	for i := 0; i < 101; i++ {
		many = append(many, fmt.Sprintf("tmod:@turbot/aws-x#/resource/types/t%d", i))
	}
	var hundred []string
	hundred = append(hundred, many[:100]...)
	cases := map[string]struct {
		types   []string
		message string
	}{
		"a hundred":  {hundred, ""},
		"101":        {many, "100"},
		"empty uri":  {[]string{testBucketType, ""}, "cannot be empty"},
		"blank uri":  {[]string{"  "}, "cannot be empty"},
		"two valid":  {[]string{testBucketType, testKeyType}, ""},
		"no types":   {nil, ""},
		"duplicates": {[]string{testBucketType, testBucketType}, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, errs := resourceTurbotGuardrail().Validate(terraform.NewResourceConfigRaw(testGuardrailRaw(rawResourceTypes(c.types...))))

			if c.message == "" && len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if c.message != "" && (len(errs) == 0 || !strings.Contains(errs[0].Error(), c.message)) {
				t.Fatalf("expected an error with %q, got %v", c.message, errs)
			}
		})
	}
}

func testGuardrailDiffWith(t *testing.T, client *apiClient.Client, oldRaw, newRaw map[string]interface{}) error {
	t.Helper()
	r := resourceTurbotGuardrail()
	var state *terraform.InstanceState
	if oldRaw != nil {
		old := schema.TestResourceDataRaw(t, r.Schema, oldRaw)
		old.SetId("401101108545745")
		state = old.State()
	}
	_, err := r.Diff(state, terraform.NewResourceConfigRaw(newRaw), client)
	return err
}

func TestGuardrailPlanRefusesResourceTypesOnAServerWithoutThem(t *testing.T) {
	server := &testGuardrailServer{supported: false}

	err := testGuardrailDiffWith(t, server.client(t), nil, testGuardrailRaw(rawResourceTypes(testBucketType)))

	if err == nil || !strings.Contains(err.Error(), "resource_types") || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("expected a plan error naming resource_types, got %v", err)
	}
}

func TestGuardrailPlanAcceptsResourceTypesOnAServerWithThem(t *testing.T) {
	server := &testGuardrailServer{supported: true}

	err := testGuardrailDiffWith(t, server.client(t), nil, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)))

	if err != nil {
		t.Fatal(err)
	}
}

// A configuration without resource_types, on a server without them, plans as before: it makes no
// request to learn what the server has.
func TestGuardrailPlanWithoutResourceTypesAsksNothing(t *testing.T) {
	server := &testGuardrailServer{supported: false}
	client := server.client(t)

	for name, newRaw := range map[string]map[string]interface{}{"left out": testGuardrailRaw(nil), "empty": testGuardrailRaw(rawResourceTypes())} {
		if err := testGuardrailDiffWith(t, client, nil, newRaw); err != nil {
			t.Fatalf("%s: %s", name, err)
		}
		if err := testGuardrailDiffWith(t, client, testGuardrailRaw(nil), newRaw); err != nil {
			t.Fatalf("%s, existing: %s", name, err)
		}
	}
	if server.introspections() != 0 || len(server.requests) != 0 {
		t.Fatalf("expected no request, got %d", len(server.requests))
	}
}

func TestGuardrailPlansAskTheServerOnce(t *testing.T) {
	server := &testGuardrailServer{supported: true}
	client := server.client(t)

	for i := 0; i < 3; i++ {
		if err := testGuardrailDiffWith(t, client, nil, testGuardrailRaw(rawResourceTypes(testBucketType))); err != nil {
			t.Fatal(err)
		}
	}
	// Create and Update input types: one request each, however many plans.
	if got := server.introspections(); got != 2 {
		t.Fatalf("expected 2 introspection requests, got %d", got)
	}
}

func TestGuardrailCreateSendsResourceTypes(t *testing.T) {
	server := &testGuardrailServer{supported: true, data: fmt.Sprintf(`{"resourceTypes":[%q,%q]}`, testBucketType, testKeyType)}
	client := server.client(t)
	d := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, testGuardrailRaw(rawResourceTypes(testKeyType, testBucketType)))

	if err := resourceTurbotGuardrailCreate(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireOwnMutations(t, "CreateGuardrail")
	input := server.sent("createGuardrail")
	if got := input["resourceTypes"]; !reflect.DeepEqual(got, []interface{}{testKeyType, testBucketType}) {
		t.Fatalf("the create sent %#v", got)
	}
	if input["type"] != testGuardrailEncryptionType || input["title"] != "tf-acc-unit" || !reflect.DeepEqual(input["mode"], map[string]interface{}{"value": "Check"}) {
		t.Fatalf("the create's other variables are not the configuration's: %#v", input)
	}
	if d.Id() != "401101108545745" {
		t.Fatalf("the guardrail's id is %q", d.Id())
	}
	if got := d.Get("resource_types").(*schema.Set).Len(); got != 2 {
		t.Fatalf("state holds %d types, want the 2 read back", got)
	}
}

func TestGuardrailCreateRefusesResourceTypesOnAServerWithoutThem(t *testing.T) {
	server := &testGuardrailServer{supported: false}
	d := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, testGuardrailRaw(rawResourceTypes(testBucketType)))

	err := resourceTurbotGuardrailCreate(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "resource_types is not supported") {
		t.Fatalf("expected the refusal, got %v", err)
	}
	if server.sent("createGuardrail") != nil || d.Id() != "" {
		t.Fatal("nothing may be created")
	}
}

func TestGuardrailUpdateSendsAnEmptyListWhenResourceTypesAreRemoved(t *testing.T) {
	server := &testGuardrailServer{supported: true, data: `null`}
	d := testGuardrailUpdateData(t, testGuardrailRaw(rawResourceTypes(testBucketType)), testGuardrailRaw(nil))

	if err := resourceTurbotGuardrailUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireOwnMutations(t, "UpdateGuardrail")
	input := server.sent("updateGuardrail")
	body, _ := json.Marshal(input["resourceTypes"])
	if input == nil || string(body) != "[]" || len(input) != 2 || input["id"] != "401101108545745" {
		t.Fatalf("the update must send its id and an empty resourceTypes, nothing else, got %#v", input)
	}
	if got := d.Get("resource_types").(*schema.Set).Len(); got != 0 {
		t.Fatalf("a guardrail with no chosen types reads back with none, got %d", got)
	}
}

func TestGuardrailReadSetsResourceTypes(t *testing.T) {
	cases := map[string]struct {
		data string
		want int
	}{
		"two chosen":       {fmt.Sprintf(`{"resourceTypes":[%q,%q]}`, testKeyType, testBucketType), 2},
		"null data":        {`null`, 0},
		"null types":       {`{"resourceTypes":null}`, 0},
		"no types in data": {`{}`, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := &testGuardrailServer{supported: true, data: c.data}
			d := testGuardrailData(t, testGuardrailRaw(nil))

			if err := resourceTurbotGuardrailRead(d, server.client(t)); err != nil {
				t.Fatal(err)
			}

			if got := d.Get("resource_types").(*schema.Set).Len(); got != c.want {
				t.Fatalf("got %d types, want %d", got, c.want)
			}
		})
	}
}

// An import reads the guardrail with no prior state: a guardrail limited to some types and one that
// covers every type must each match the configuration that describes them, with no plan changes.
func TestGuardrailImportThenPlanShowsNoChange(t *testing.T) {
	r := resourceTurbotGuardrail()
	cases := map[string]struct {
		data   string
		config map[string]interface{}
	}{
		"limited":     {fmt.Sprintf(`{"resourceTypes":[%q,%q]}`, testBucketType, testKeyType), testGuardrailRaw(rawResourceTypes(testKeyType, testBucketType))},
		"every type":  {`null`, testGuardrailRaw(nil)},
		"empty write": {`null`, testGuardrailRaw(rawResourceTypes())},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := &testGuardrailServer{supported: true, data: c.data}
			d := r.Data(nil)
			d.SetId("401101108545745")

			imported, err := resourceTurbotGuardrailImport(d, server.client(t))
			if err != nil {
				t.Fatal(err)
			}

			diff, err := r.Diff(imported[0].State(), terraform.NewResourceConfigRaw(c.config), nil)
			if err != nil {
				t.Fatal(err)
			}
			if diff != nil && diff.Attributes["resource_types.#"] != nil {
				t.Fatalf("resource_types shows a change after import: %v", diff)
			}
		})
	}
}

// Guardrails 5.61 has no resourceTypes, and its guardrail data holds none: a refresh reads as
// before. The only question it asks the server is whether to select severity, and it asks that once.
func TestGuardrailReadOnAServerWithoutResourceTypesCoversEveryType(t *testing.T) {
	server := &testGuardrailServer{supported: false, data: `{}`}
	d := testGuardrailData(t, testGuardrailRaw(nil))

	if err := resourceTurbotGuardrailRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if got := d.Get("resource_types").(*schema.Set).Len(); got != 0 {
		t.Fatalf("got %d types", got)
	}
	if len(server.requests) != 2 || server.introspections() != 1 {
		t.Fatalf("a read asks once whether the server has severity, then reads, got %d requests", len(server.requests))
	}
	if strings.Contains(server.requests[1].Query, "severity") {
		t.Fatal("a read on a server without severity must not select it")
	}
}

func TestGuardrailUpdateSendsTheChosenTypes(t *testing.T) {
	server := &testGuardrailServer{supported: true, data: fmt.Sprintf(`{"resourceTypes":[%q]}`, testKeyType)}
	d := testGuardrailUpdateData(t, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)), testGuardrailRaw(rawResourceTypes(testKeyType)))

	if err := resourceTurbotGuardrailUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireOwnMutations(t, "UpdateGuardrail")
	want := map[string]interface{}{"id": "401101108545745", "resourceTypes": []interface{}{testKeyType}}
	if got := server.sent("updateGuardrail"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the update sent %#v, want %#v", got, want)
	}
	if got := d.Get("resource_types").(*schema.Set).List(); !reflect.DeepEqual(got, []interface{}{testKeyType}) {
		t.Fatalf("state holds %v", got)
	}
}

func TestGuardrailUpdateRefusesResourceTypesOnAServerWithoutThem(t *testing.T) {
	server := &testGuardrailServer{supported: false}
	d := testGuardrailUpdateData(t, testGuardrailRaw(nil), testGuardrailRaw(rawResourceTypes(testBucketType)))

	err := resourceTurbotGuardrailUpdate(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "resource_types is not supported") {
		t.Fatalf("expected the refusal, got %v", err)
	}
	server.requireOwnMutations(t)
}

func TestGuardrailDeleteWithResourceTypesUsesItsOwnMutation(t *testing.T) {
	server := &testGuardrailServer{supported: true}
	d := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, testGuardrailRaw(rawResourceTypes(testBucketType, testKeyType)))
	d.SetId("401101108545745")

	if err := resourceTurbotGuardrailDelete(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireOwnMutations(t, "DeleteGuardrail")
	if got := server.queryVariables("deleteGuardrail"); !reflect.DeepEqual(got, map[string]interface{}{"id": "401101108545745"}) {
		t.Fatalf("the delete sent %#v", got)
	}
	if d.Id() != "" {
		t.Fatalf("the id is %q", d.Id())
	}
}

func TestGuardrailReadAndImportWriteNothing(t *testing.T) {
	server := &testGuardrailServer{supported: true, data: fmt.Sprintf(`{"resourceTypes":[%q,%q]}`, testBucketType, testKeyType)}
	client := server.client(t)
	r := resourceTurbotGuardrail()
	d := r.Data(nil)
	d.SetId("401101108545745")

	if _, err := resourceTurbotGuardrailImport(d, client); err != nil {
		t.Fatal(err)
	}
	if err := resourceTurbotGuardrailRead(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireOwnMutations(t)
	if got := server.queryVariables("ReadGuardrail"); !reflect.DeepEqual(got, map[string]interface{}{"id": "401101108545745"}) {
		t.Fatalf("the read sent %#v", got)
	}
	if got := d.Get("resource_types").(*schema.Set).Len(); got != 2 {
		t.Fatalf("state holds %d types", got)
	}
}
