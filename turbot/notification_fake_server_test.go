package turbot

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/machinebox/graphql"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

// fakeNotificationServer is a Guardrails API with notification plans and templates, kept in memory.
// It does what the real one does in the ways the provider relies on: a null read for a missing
// object, one default for each kind (or each kind and sender), refusals of a delete the real server
// refuses, and an update that leaves out what the input leaves out. It records each request.
type fakeNotificationServer struct {
	mu sync.Mutex

	// supported says whether the API has notification plans and templates at all, and previewOn
	// whether the feature flag is on.
	supported bool
	previewOn bool
	version   string

	plans     map[string]*fakePlan
	templates map[string]*fakeTemplate
	nextId    int
	// inUse names plans a guardrail uses, so deleting one is refused.
	inUse map[string]bool
	// pageSize makes a list answer in pages of that many, when it is set.
	pageSize int
	// readError makes every read of a plan or template fail, to show a failed read is no gone.
	readError string
	// flagError makes a read of the feature flag fail.
	flagError string

	requests []fakeRequest
}

type fakeRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables"`
}

type fakePlan struct {
	Id, Title, Description, Kind string
	IsDefault, BuiltIn           bool
	Akas                         []string
	Rules, Reminders             interface{}
}

type fakeTemplate struct {
	Id, Title, Description, Kind, Sender string
	Subject, Body                        *string
	IsDefault, Shipped                   bool
	Akas                                 []string
}

var shippedReminders = []interface{}{
	map[string]interface{}{"waitAtLeast": "1d", "warnBefore": "3d"},
	map[string]interface{}{"waitAtLeast": "7d", "warnBefore": "14d"},
}

func newFakeNotificationServer() *fakeNotificationServer {
	s := &fakeNotificationServer{
		supported: true,
		previewOn: true,
		version:   "5.63.0",
		plans:     map[string]*fakePlan{},
		templates: map[string]*fakeTemplate{},
		inUse:     map[string]bool{},
	}
	for _, kind := range notificationPlanKinds {
		s.plans["builtin-"+kind] = &fakePlan{Id: "builtin-" + kind, Title: "Built-in " + kind, Kind: kind, IsDefault: true, BuiltIn: true,
			Akas: []string{"turbot://notificationPlan/" + kind}, Rules: []interface{}{}, Reminders: shippedReminders}
	}
	cases := map[string][]string{}
	for _, kind := range notificationTemplateKinds {
		cases["email"] = append(cases["email"], kind)
	}
	cases["slack"] = notificationSlackKinds
	for sender, kinds := range cases {
		for _, kind := range kinds {
			id := "shipped-" + kind + "-" + sender
			body := "shipped body"
			subject := "shipped subject"
			t := &fakeTemplate{Id: id, Title: "Shipped " + kind + " " + sender, Kind: kind, Sender: sender, Body: &body, IsDefault: true, Shipped: true,
				Akas: []string{"turbot://notificationTemplate/" + kind + "/" + sender}}
			if sender == "email" {
				t.Subject = &subject
			}
			s.templates[id] = t
		}
	}
	return s
}

func (s *fakeNotificationServer) client(t *testing.T) *apiClient.Client {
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

var operationName = regexp.MustCompile(`^\s*(?:query|mutation) (\w+)`)

func graphqlError(message string) string {
	encoded, _ := json.Marshal(message)
	return `{"data":null,"errors":[{"message":` + string(encoded) + `}]}`
}

func data(value interface{}) string {
	encoded, _ := json.Marshal(map[string]interface{}{"data": value})
	return string(encoded)
}

func (p *fakePlan) json() map[string]interface{} {
	var description interface{}
	if p.Description != "" {
		description = p.Description
	}
	return map[string]interface{}{"id": p.Id, "title": p.Title, "description": description, "kind": p.Kind, "isDefault": p.IsDefault,
		"builtIn": p.BuiltIn, "akas": p.Akas, "rules": p.Rules, "reminders": p.Reminders}
}

func (t *fakeTemplate) json() map[string]interface{} {
	var description interface{}
	if t.Description != "" {
		description = t.Description
	}
	return map[string]interface{}{"id": t.Id, "title": t.Title, "description": description, "kind": t.Kind, "sender": t.Sender,
		"subject": t.Subject, "body": t.Body, "isDefault": t.IsDefault, "shipped": t.Shipped, "akas": t.Akas}
}

func (s *fakeNotificationServer) findPlan(id string) *fakePlan {
	for _, p := range s.plans {
		if p.Id == id || helpers.SliceContains(p.Akas, id) {
			return p
		}
	}
	return nil
}

func (s *fakeNotificationServer) findTemplate(id string) *fakeTemplate {
	for _, t := range s.templates {
		if t.Id == id || helpers.SliceContains(t.Akas, id) {
			return t
		}
	}
	return nil
}

func (s *fakeNotificationServer) answer(request fakeRequest) string {
	match := operationName.FindStringSubmatch(request.Query)
	if match == nil {
		return graphqlError("unknown operation")
	}
	vars := request.Variables
	input, _ := vars["input"].(map[string]interface{})
	id, _ := vars["id"].(string)

	switch match[1] {
	case "InputFields":
		if s.supported {
			return data(map[string]interface{}{"type": map[string]interface{}{"inputFields": []interface{}{
				map[string]interface{}{"name": "title"}, map[string]interface{}{"name": "kind"}, map[string]interface{}{"name": "rules"}, map[string]interface{}{"name": "sender"}}}})
		}
		return data(map[string]interface{}{"type": nil})
	case "FeatureFlag":
		if s.flagError != "" {
			return graphqlError(s.flagError)
		}
		return data(map[string]interface{}{"featureFlag": map[string]interface{}{"enabled": s.previewOn}})
	case "ReadPolicyValue":
		return data(map[string]interface{}{"policyValue": map[string]interface{}{"value": s.version}})
	}
	if !s.supported {
		return graphqlError("Cannot query field on type")
	}
	if !s.previewOn {
		return graphqlError("Feature flag NOTIFICATIONS_V2 is not enabled")
	}
	switch match[1] {
	case "CreateNotificationPlan":
		s.nextId++
		plan := &fakePlan{Id: fmt.Sprintf("plan-%d", s.nextId), Kind: input["kind"].(string), Title: input["title"].(string), Rules: input["rules"], Reminders: shippedReminders}
		plan.Akas = []string{}
		if d, ok := input["description"].(string); ok {
			plan.Description = d
		}
		if r, ok := input["reminders"]; ok && r != nil {
			plan.Reminders = r
		}
		s.plans[plan.Id] = plan
		return data(map[string]interface{}{"plan": map[string]interface{}{"id": plan.Id}})
	case "ReadNotificationPlan":
		if s.readError != "" {
			return graphqlError(s.readError)
		}
		if plan := s.findPlan(id); plan != nil {
			return data(map[string]interface{}{"plan": plan.json()})
		}
		return data(map[string]interface{}{"plan": nil})
	case "ListNotificationPlans":
		var all []interface{}
		for _, key := range sortedKeys(s.plans) {
			all = append(all, s.plans[key].json())
		}
		items, next := s.page(all, vars["paging"])
		return data(map[string]interface{}{"plans": map[string]interface{}{"paging": map[string]interface{}{"next": next}, "items": items}})
	case "UpdateNotificationPlan":
		plan := s.findPlan(input["id"].(string))
		if plan == nil {
			return graphqlError("Not Found: plan")
		}
		if v, ok := input["title"]; ok {
			plan.Title = v.(string)
		}
		if v, ok := input["description"]; ok {
			plan.Description, _ = v.(string)
		}
		if v, ok := input["rules"]; ok {
			plan.Rules = v
		}
		if v, ok := input["reminders"]; ok {
			if v == nil {
				plan.Reminders = shippedReminders
			} else {
				plan.Reminders = v
			}
		}
		return data(map[string]interface{}{"plan": map[string]interface{}{"id": plan.Id}})
	case "MakeNotificationPlanDefault":
		plan := s.findPlan(id)
		if plan == nil {
			return graphqlError("Not Found: plan")
		}
		for _, other := range s.plans {
			if other.Kind == plan.Kind {
				other.IsDefault = false
			}
		}
		plan.IsDefault = true
		return data(map[string]interface{}{"plan": map[string]interface{}{"id": plan.Id, "isDefault": true}})
	case "DeleteNotificationPlan":
		plan := s.findPlan(id)
		switch {
		case plan == nil:
			return graphqlError("Bad user input: no such plan")
		case plan.BuiltIn:
			return graphqlError("A built-in notification plan cannot be deleted")
		case plan.IsDefault:
			return graphqlError("The default notification plan of its kind cannot be deleted")
		case s.inUse[plan.Id]:
			return graphqlError("Notification plan is used by 2 guardrails and cannot be deleted")
		}
		delete(s.plans, plan.Id)
		return data(map[string]interface{}{"plan": map[string]interface{}{"id": plan.Id}})

	case "CreateNotificationTemplate":
		s.nextId++
		t := &fakeTemplate{Id: fmt.Sprintf("template-%d", s.nextId), Title: input["title"].(string), Kind: input["kind"].(string), Sender: input["sender"].(string), Akas: []string{}}
		body := input["body"].(string)
		t.Body = &body
		if v, ok := input["subject"].(string); ok {
			t.Subject = &v
		}
		if v, ok := input["description"].(string); ok {
			t.Description = v
		}
		s.templates[t.Id] = t
		return data(map[string]interface{}{"template": map[string]interface{}{"id": t.Id}})
	case "ReadNotificationTemplate":
		if s.readError != "" {
			return graphqlError(s.readError)
		}
		if t := s.findTemplate(id); t != nil {
			return data(map[string]interface{}{"template": t.json()})
		}
		return data(map[string]interface{}{"template": nil})
	case "ListNotificationTemplates":
		var all []interface{}
		for _, key := range sortedKeys(s.templates) {
			all = append(all, s.templates[key].json())
		}
		items, next := s.page(all, vars["paging"])
		return data(map[string]interface{}{"templates": map[string]interface{}{"paging": map[string]interface{}{"next": next}, "items": items}})
	case "UpdateNotificationTemplate":
		t := s.findTemplate(input["id"].(string))
		if t == nil {
			return graphqlError("Not Found: template")
		}
		if t.IsDefault && (input["kind"] != nil || input["sender"] != nil) {
			return graphqlError("The default template of a case keeps its kind and sender")
		}
		if v, ok := input["title"]; ok {
			t.Title = v.(string)
		}
		if v, ok := input["description"]; ok {
			t.Description, _ = v.(string)
		}
		if v, ok := input["kind"].(string); ok {
			t.Kind = v
		}
		if v, ok := input["sender"].(string); ok {
			t.Sender = v
			if v == "slack" {
				t.Subject = nil
			}
		}
		if v, ok := input["subject"]; ok {
			if str, isStr := v.(string); isStr {
				t.Subject = &str
			} else {
				t.Subject = nil
			}
		}
		if v, ok := input["body"].(string); ok {
			t.Body = &v
		}
		return data(map[string]interface{}{"template": map[string]interface{}{"id": t.Id}})
	case "MakeNotificationTemplateDefault":
		t := s.findTemplate(id)
		if t == nil {
			return graphqlError("Not Found: template")
		}
		for _, other := range s.templates {
			if other.Kind == t.Kind && other.Sender == t.Sender {
				other.IsDefault = false
			}
		}
		t.IsDefault = true
		return data(map[string]interface{}{"template": map[string]interface{}{"id": t.Id, "isDefault": true}})
	case "DeleteNotificationTemplate":
		t := s.findTemplate(id)
		switch {
		case t == nil:
			return graphqlError("Bad user input: no such template")
		case t.Shipped:
			return graphqlError("A shipped notification template cannot be deleted")
		case t.IsDefault:
			return graphqlError("The default template of a case cannot be deleted")
		}
		delete(s.templates, t.Id)
		return data(map[string]interface{}{"template": map[string]interface{}{"id": t.Id}})
	}
	return graphqlError("unknown operation " + match[1])
}

// page answers a list in pages when pageSize is set. The cursor is the index to start at.
func (s *fakeNotificationServer) page(all []interface{}, cursor interface{}) ([]interface{}, interface{}) {
	if s.pageSize <= 0 {
		return all, nil
	}
	start := 0
	if text, ok := cursor.(string); ok {
		fmt.Sscanf(text, "%d", &start)
	}
	end := start + s.pageSize
	if end >= len(all) {
		return all[start:], nil
	}
	return all[start:end], fmt.Sprint(end)
}

func (s *fakeNotificationServer) addPlan(plan *fakePlan) *fakePlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	if plan.Akas == nil {
		plan.Akas = []string{}
	}
	if plan.Rules == nil {
		plan.Rules = []interface{}{}
	}
	if plan.Reminders == nil {
		plan.Reminders = shippedReminders
	}
	s.plans[plan.Id] = plan
	return plan
}

func (s *fakeNotificationServer) addTemplate(t *fakeTemplate) *fakeTemplate {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.Akas == nil {
		t.Akas = []string{}
	}
	s.templates[t.Id] = t
	return t
}

func ptr(s string) *string { return &s }

// writes is the operation name of each write the server was sent, in order.
func (s *fakeNotificationServer) writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for _, request := range s.requests {
		if match := operationName.FindStringSubmatch(request.Query); match != nil && strings.HasPrefix(request.Query, "mutation") {
			names = append(names, match[1])
		}
	}
	return names
}

// requireWrites fails when the server was written any way but through the type's own mutations,
// or the writes were not these, in this order.
func (s *fakeNotificationServer) requireWrites(t *testing.T, want ...string) {
	t.Helper()
	s.mu.Lock()
	for _, request := range s.requests {
		for _, generic := range []string{"createResource", "updateResource", "putResource", "deleteResource"} {
			if strings.Contains(request.Query, generic) {
				s.mu.Unlock()
				t.Fatalf("an object was written with %s, not its own mutation", generic)
			}
		}
		if strings.Contains(request.Query, `"`) {
			s.mu.Unlock()
			t.Fatalf("a query holds a string literal, where its values belong in variables:\n%s", request.Query)
		}
	}
	s.mu.Unlock()
	got := s.writes()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("writes sent %v, want %v", got, want)
	}
}

// variablesOf is the variables of the n-th request (from 0) that ran this operation, or nil.
func (s *fakeNotificationServer) variablesOf(operation string, n int) map[string]interface{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, request := range s.requests {
		if match := operationName.FindStringSubmatch(request.Query); match != nil && match[1] == operation {
			if n == 0 {
				return request.Variables
			}
			n--
		}
	}
	return nil
}

// inputOf is the `input` variable of the first request that ran this operation.
func (s *fakeNotificationServer) inputOf(operation string) map[string]interface{} {
	input, _ := s.variablesOf(operation, 0)["input"].(map[string]interface{})
	return input
}

func (s *fakeNotificationServer) count(operation string) int {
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

func (s *fakeNotificationServer) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}
