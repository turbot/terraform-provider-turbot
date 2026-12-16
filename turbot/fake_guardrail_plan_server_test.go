package turbot

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/machinebox/graphql"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

// fakeGuardrailPlanServer is a Guardrails API that keeps guardrails in memory and does what the real one
// does with a guardrail's severity and notification plan, as the issue states it:
//
//   - create stores the severity and the plan it is sent; an id or an aka of a guardrail plan is held as the plan's id,
//     in the `notificationPlanId` key of the guardrail's data, and a plan that is not a guardrail plan is refused;
//   - an update changes what its input names: a key that is passed sets the value, a null clears it, and a key that is
//     left out changes nothing;
//   - a read answers `severity` only when the document selects it, and the server refuses a document that selects a
//     field it does not have, and an input that has a field it does not have, as Guardrails 5.61 does.
//
// It records each request, so a test can say which writes were sent and with what variables.
type fakeGuardrailPlanServer struct {
	mu sync.Mutex

	// hasSeverity and hasPlan say whether the API has the two fields (Guardrails 5.63), and previewOn whether the
	// Notifications preview is on.
	hasSeverity, hasPlan, previewOn bool
	version                         string

	plans      map[string]*fakePlan
	guardrails map[string]*fakeGuardrailRow
	nextId     int
	requests   []fakeRequest
}

type fakeGuardrailRow struct {
	Id, Title, Description, Mode, AccountFilter, ResourceFilter, GracePeriod string
	Severity                                                                 string
	PlanId                                                                   string
}

const (
	testGuardrailPlanA        = "plan-a"
	testGuardrailPlanB        = "plan-b"
	testGuardrailBuiltInAka   = "turbot://notificationPlan/guardrail"
	testGuardrailWorkspacePln = "plan-workspace"
)

func newFakeGuardrailPlanServer() *fakeGuardrailPlanServer {
	s := &fakeGuardrailPlanServer{
		hasSeverity: true,
		hasPlan:     true,
		previewOn:   true,
		version:     "5.63.0",
		plans:       map[string]*fakePlan{},
		guardrails:  map[string]*fakeGuardrailRow{},
	}
	s.plans["builtin-guardrail"] = &fakePlan{Id: "builtin-guardrail", Title: "Built-in guardrail", Kind: "guardrail", IsDefault: true, BuiltIn: true, Akas: []string{testGuardrailBuiltInAka}}
	s.plans[testGuardrailPlanA] = &fakePlan{Id: testGuardrailPlanA, Title: "Plan A", Kind: "guardrail", Akas: []string{"plan-a-aka"}}
	s.plans[testGuardrailPlanB] = &fakePlan{Id: testGuardrailPlanB, Title: "Plan B", Kind: "guardrail"}
	s.plans[testGuardrailWorkspacePln] = &fakePlan{Id: testGuardrailWorkspacePln, Title: "Workspace plan", Kind: "workspace"}
	return s
}

// olderServer is Guardrails 5.61: no severity, no notification plan and no preview.
func (s *fakeGuardrailPlanServer) olderServer() *fakeGuardrailPlanServer {
	s.hasSeverity, s.hasPlan, s.previewOn, s.version = false, false, false, "5.61.0"
	return s
}

func (s *fakeGuardrailPlanServer) client(t *testing.T) *apiClient.Client {
	t.Helper()
	server := httptest.NewServer(schemacheck.Handler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var request fakeRequest
		_ = json.Unmarshal(body, &request)
		s.mu.Lock()
		s.requests = append(s.requests, request)
		answer := s.answer(request)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answer)
	})))
	t.Cleanup(server.Close)
	return &apiClient.Client{Graphql: graphql.NewClient(server.URL + "/graphql")}
}

func (s *fakeGuardrailPlanServer) findPlan(ref string) *fakePlan {
	for _, plan := range s.plans {
		if plan.Id == ref || helpers.SliceContains(plan.Akas, ref) {
			return plan
		}
	}
	return nil
}

// guardrailPlanInputFields is what the create and the update input have besides the two fields.
var guardrailPlanInputFields = []string{"title", "description", "mode", "resourceTypes"}

func (s *fakeGuardrailPlanServer) answer(request fakeRequest) string {
	match := operationName.FindStringSubmatch(request.Query)
	if match == nil {
		return graphqlError("unknown operation")
	}
	vars := request.Variables
	input, _ := vars["input"].(map[string]interface{})
	id, _ := vars["id"].(string)

	switch match[1] {
	case "InputFields":
		var fields []interface{}
		for _, name := range guardrailPlanInputFields {
			fields = append(fields, map[string]interface{}{"name": name})
		}
		if s.hasSeverity {
			fields = append(fields, map[string]interface{}{"name": "severity"})
		}
		if s.hasPlan {
			fields = append(fields, map[string]interface{}{"name": "notificationPlanId"})
		}
		return data(map[string]interface{}{"type": map[string]interface{}{"inputFields": fields}})
	case "FeatureFlag":
		return data(map[string]interface{}{"featureFlag": map[string]interface{}{"enabled": s.previewOn}})
	case "ReadPolicyValue":
		return data(map[string]interface{}{"policyValue": map[string]interface{}{"value": s.version}})
	case "ReadNotificationPlan":
		if plan := s.findPlan(id); plan != nil {
			return data(map[string]interface{}{"plan": plan.json()})
		}
		return data(map[string]interface{}{"plan": nil})
	case "ReadGuardrailType":
		return data(map[string]interface{}{"guardrailType": map[string]interface{}{"uri": testGuardrailEncryptionType, "policyTypes": map[string]interface{}{"items": []interface{}{}}}})
	case "CreateGuardrail":
		if message := s.refuseInput(input); message != "" {
			return graphqlError(message)
		}
		s.nextId++
		row := &fakeGuardrailRow{Id: fmt.Sprintf("guardrail-%d", s.nextId)}
		s.guardrails[row.Id] = row
		if message := s.apply(row, input); message != "" {
			delete(s.guardrails, row.Id)
			return graphqlError(message)
		}
		return data(map[string]interface{}{"guardrail": map[string]interface{}{"turbot": map[string]interface{}{"id": row.Id}}})
	case "UpdateGuardrail":
		if message := s.refuseInput(input); message != "" {
			return graphqlError(message)
		}
		row := s.guardrails[fmt.Sprint(input["id"])]
		if row == nil {
			return graphqlError("Not Found: guardrail")
		}
		if message := s.apply(row, input); message != "" {
			return graphqlError(message)
		}
		return data(map[string]interface{}{"guardrail": map[string]interface{}{"turbot": map[string]interface{}{"id": row.Id}}})
	case "DeleteGuardrail":
		if s.guardrails[id] == nil {
			return graphqlError("Bad user input: no such guardrail")
		}
		delete(s.guardrails, id)
		return data(map[string]interface{}{"guardrail": map[string]interface{}{"turbot": map[string]interface{}{"id": id}}})
	case "ReadGuardrail":
		if strings.Contains(request.Query, "severity") && !s.hasSeverity {
			return graphqlError(`Cannot query field "severity" on type "Guardrail".`)
		}
		row := s.guardrails[id]
		if row == nil {
			return data(map[string]interface{}{"guardrail": nil})
		}
		return data(map[string]interface{}{"guardrail": s.readRow(row, strings.Contains(request.Query, "severity"))})
	}
	return graphqlError("fake Guardrails: no answer for " + match[1])
}

// refuseInput is the refusal GraphQL makes of an input with a field its type does not have.
func (s *fakeGuardrailPlanServer) refuseInput(input map[string]interface{}) string {
	for field, has := range map[string]bool{"severity": s.hasSeverity, "notificationPlanId": s.hasPlan} {
		if _, sent := input[field]; sent && !has {
			return fmt.Sprintf(`Variable "$input" got invalid value; Field "%s" is not defined by type "GuardrailInput".`, field)
		}
	}
	return ""
}

// apply writes what the input names to the row. The caller refuses an input with a field the API lacks first.
func (s *fakeGuardrailPlanServer) apply(row *fakeGuardrailRow, input map[string]interface{}) string {
	text := func(key string, into *string) {
		if value, ok := input[key]; ok {
			*into, _ = value.(string)
		}
	}
	text("title", &row.Title)
	text("description", &row.Description)
	text("accountFilter", &row.AccountFilter)
	text("resourceFilter", &row.ResourceFilter)
	text("gracePeriod", &row.GracePeriod)
	if mode, ok := input["mode"].(map[string]interface{}); ok {
		row.Mode, _ = mode["value"].(string)
	}
	if value, ok := input["severity"]; ok {
		if value == nil {
			row.Severity = ""
		} else {
			level, _ := value.(string)
			if !helpers.SliceContains(apiClient.GuardrailSeverities, level) {
				return fmt.Sprintf(`Value "%s" does not exist in "GuardrailSeverity" enum.`, level)
			}
			row.Severity = level
		}
	}
	if value, ok := input["notificationPlanId"]; ok {
		if value == nil {
			row.PlanId = ""
			return ""
		}
		if !s.previewOn {
			return "Feature flag NOTIFICATIONS_V2 is not enabled"
		}
		plan := s.findPlan(fmt.Sprint(value))
		switch {
		case plan == nil:
			return fmt.Sprintf("Not Found: notification plan %v", value)
		case plan.Kind != "guardrail":
			return fmt.Sprintf("Bad user input: notification plan %s is not a guardrail plan", plan.Id)
		}
		row.PlanId = plan.Id
	}
	return ""
}

func (s *fakeGuardrailPlanServer) readRow(row *fakeGuardrailRow, withSeverity bool) map[string]interface{} {
	nullable := func(value string) interface{} {
		if value == "" {
			return nil
		}
		return value
	}
	guardrailData := map[string]interface{}{}
	if row.PlanId != "" {
		guardrailData["notificationPlanId"] = row.PlanId
	}
	out := map[string]interface{}{
		"title":            row.Title,
		"description":      nullable(row.Description),
		"gracePeriod":      nullable(row.GracePeriod),
		"accountFilter":    nullable(row.AccountFilter),
		"accountFilterId":  nil,
		"resourceFilter":   nullable(row.ResourceFilter),
		"resourceFilterId": nil,
		"data":             guardrailData,
		"type":             map[string]interface{}{"uri": testGuardrailEncryptionType, "policyTypes": map[string]interface{}{"items": []interface{}{}}},
		"settings": map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"type":  map[string]interface{}{"uri": "tmod:@turbot/aws-s3#/policy/types/bucketEncryptionAtRestGuardrailMode"},
			"value": row.Mode, "valueSource": row.Mode + "\n", "isCalculated": false, "template": nil, "templateInput": nil,
		}}},
		"turbot": map[string]interface{}{"id": row.Id, "akas": nil, "tags": map[string]interface{}{}},
	}
	if withSeverity {
		out["severity"] = nullable(row.Severity)
	}
	return out
}

// mutations is the operation name of each write the server was sent, in order.
func (s *fakeGuardrailPlanServer) mutations() []string {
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

// writes are the input of each write to one mutation, in order.
func (s *fakeGuardrailPlanServer) writes(mutation string) []map[string]interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	var inputs []map[string]interface{}
	for _, request := range s.requests {
		if match := mutationName.FindStringSubmatch(request.Query); match != nil && match[1] == mutation {
			input, _ := request.Variables["input"].(map[string]interface{})
			if input == nil {
				input = request.Variables
			}
			inputs = append(inputs, input)
		}
	}
	return inputs
}

// requests of one operation, by its name.
func (s *fakeGuardrailPlanServer) count(operation string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, request := range s.requests {
		if match := operationName.FindStringSubmatch(request.Query); match != nil && match[1] == operation {
			count++
		}
	}
	return count
}

// readDocuments are the documents of every read of a guardrail.
func (s *fakeGuardrailPlanServer) readDocuments() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var documents []string
	for _, request := range s.requests {
		if match := operationName.FindStringSubmatch(request.Query); match != nil && match[1] == "ReadGuardrail" {
			documents = append(documents, request.Query)
		}
	}
	return documents
}

// forget drops what was recorded, and keeps the guardrails.
func (s *fakeGuardrailPlanServer) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}

// row is the one guardrail the server holds, or nil.
func (s *fakeGuardrailPlanServer) row() *fakeGuardrailRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.guardrails {
		copied := *row
		return &copied
	}
	return nil
}

// set changes the guardrail behind the provider's back, as a person in the console would.
func (s *fakeGuardrailPlanServer) set(change func(*fakeGuardrailRow)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.guardrails {
		change(row)
	}
}
