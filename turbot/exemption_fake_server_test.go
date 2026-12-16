package turbot

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/machinebox/graphql"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
)

// fakeExemptionServer is a Guardrails API with exemptions, kept in memory, on top of the fake
// notification server: that one answers the server-support and preview checks, the version, and
// notification plans, and keeps the log of requests. It does what the real API does in the ways the
// provider relies on: a null read for a missing id, an input refused when it holds a field the
// server's input type lacks (Guardrails 5.61 has no notificationPlanId), an effect read back in lower
// case with spaces, an expiry read back as a UTC timestamp, a typed filter's text copied onto the
// exemption, guardrails answered a page at a time, and an update that leaves out what the input
// leaves out.
type fakeExemptionServer struct {
	*fakeNotificationServer

	exemptions map[string]*fakeExemption
	// filters are the Resource typed filters, id to text.
	filters map[string]string
	// guardrailPageSize makes an exemption's guardrails answer in pages of that many, when it is set.
	guardrailPageSize int
	// exemptionReadError makes every read of an exemption fail; deleteRefusal makes a delete fail.
	exemptionReadError string
	deleteRefusal      string
}

type fakeExemption struct {
	Id, Title, Description, ResourceFilter, ResourceFilterId string
	Effect, Reason, Expires, NotificationPlanId              string
	Akas                                                     []string
	Tags                                                     map[string]interface{}
	Guardrails                                               []string
}

// newFakeExemptionServer is a server like Guardrails 5.63 with the Notifications preview on. Set
// supported to false (and version to 5.61.0) for a server without notification plans.
func newFakeExemptionServer() *fakeExemptionServer {
	return &fakeExemptionServer{
		fakeNotificationServer: newFakeNotificationServer(),
		exemptions:             map[string]*fakeExemption{},
		filters:                map[string]string{"filter-1": "resourceTypeId:'tmod:@turbot/aws-s3#/resource/types/bucket' level:self", "filter-2": "tags:tf-acc=none"},
	}
}

func (s *fakeExemptionServer) client(t *testing.T) *apiClient.Client {
	t.Helper()
	server := httptest.NewServer(schemacheck.Handler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var request fakeRequest
		_ = json.Unmarshal(body, &request)
		s.mu.Lock()
		s.requests = append(s.requests, request)
		answer, ok := s.answerExemption(request)
		if !ok {
			answer = s.fakeNotificationServer.answer(request)
		}
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answer)
	})))
	t.Cleanup(server.Close)
	return &apiClient.Client{Graphql: graphql.NewClient(server.URL + "/graphql")}
}

// providers is the provider the Terraform test harness runs, configured to talk to this server.
func (s *fakeExemptionServer) providers(t *testing.T) map[string]terraform.ResourceProvider {
	client := s.client(t)
	p := Provider().(*schema.Provider)
	p.ConfigureFunc = func(*schema.ResourceData) (interface{}, error) { return client, nil }
	return map[string]terraform.ResourceProvider{"turbot": p}
}

var fakeExemptionEffects = map[string]string{"CHECK": "check", "MUTE": "mute", "ENFORCE_IF_NEW": "enforce if new"}

// fakeExpiry stores an expiry the way the API does: a UTC timestamp, a bare date at midnight UTC.
func fakeExpiry(text string) (string, error) {
	instant, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		if instant, err = time.Parse("2006-01-02T15:04:05.999999999", text); err != nil {
			if instant, err = time.Parse("2006-01-02", text); err != nil {
				return "", fmt.Errorf("Invalid expires: %s", text)
			}
		}
	}
	return instant.UTC().Format("2006-01-02T15:04:05.000Z"), nil
}

func (e *fakeExemption) json(next interface{}, guardrails []interface{}) map[string]interface{} {
	orNull := func(value string) interface{} {
		if value == "" {
			return nil
		}
		return value
	}
	exemptionData := map[string]interface{}{}
	if e.NotificationPlanId != "" {
		exemptionData["notificationPlanId"] = e.NotificationPlanId
	}
	items := []interface{}{}
	for _, id := range guardrails {
		items = append(items, map[string]interface{}{"turbot": map[string]interface{}{"id": id}})
	}
	return map[string]interface{}{
		"title": e.Title, "description": orNull(e.Description), "resourceFilter": orNull(e.ResourceFilter),
		"resourceFilterId": orNull(e.ResourceFilterId), "effect": e.Effect, "reason": e.Reason, "expires": orNull(e.Expires),
		"data":       exemptionData,
		"turbot":     map[string]interface{}{"id": e.Id, "akas": e.Akas, "tags": e.Tags},
		"guardrails": map[string]interface{}{"paging": map[string]interface{}{"next": next}, "items": items},
	}
}

// refuseUnknownFields is the server's refusal of an input field its input type does not have.
func (s *fakeExemptionServer) refuseUnknownFields(typeName string, input map[string]interface{}) (string, bool) {
	allowed := map[string]bool{"id": typeName == "UpdateExemptionInput", "resourceFilter": true, "resourceFilterId": true, "effect": true,
		"reason": true, "expires": true, "title": true, "description": true, "akas": true, "tags": true, "guardrails": true,
		"notificationPlanId": s.supported}
	for key := range input {
		if !allowed[key] {
			return graphqlError(fmt.Sprintf("Variable $input got invalid value; Field %s is not defined by type %s.", key, typeName)), true
		}
	}
	return "", false
}

// setFilter applies a filter of the input: one passed replaces the filter and clears the other kind.
func (s *fakeExemptionServer) setFilter(e *fakeExemption, input map[string]interface{}) string {
	text, hasText := input["resourceFilter"]
	id, hasId := input["resourceFilterId"]
	switch {
	case hasText && hasId:
		return "Pass resourceFilter or resourceFilterId, not both"
	case hasId:
		filter, ok := s.filters[fmt.Sprint(id)]
		if !ok {
			return "Not Found: typed filter " + fmt.Sprint(id)
		}
		e.ResourceFilterId, e.ResourceFilter = fmt.Sprint(id), filter
	case hasText:
		trimmed := strings.TrimSpace(fmt.Sprint(text))
		if trimmed == "" {
			return "resourceFilter cannot be empty"
		}
		e.ResourceFilterId, e.ResourceFilter = "", trimmed
	}
	return ""
}

func (s *fakeExemptionServer) setNotificationPlan(e *fakeExemption, value interface{}) string {
	if value == nil {
		e.NotificationPlanId = ""
		return ""
	}
	plan := s.findPlan(value.(string))
	if plan == nil || plan.Kind != "guardrail" {
		return "Not Found: guardrail notification plan " + value.(string)
	}
	e.NotificationPlanId = plan.Id
	return ""
}

func fakeStrings(value interface{}) []string {
	list, _ := value.([]interface{})
	out := []string{}
	for _, item := range list {
		out = append(out, item.(string))
	}
	return out
}

// answerExemption answers the exemption operations, and says false for any other.
func (s *fakeExemptionServer) answerExemption(request fakeRequest) (string, bool) {
	match := operationName.FindStringSubmatch(request.Query)
	if match == nil || !strings.Contains(match[1], "Exemption") {
		return "", false
	}
	vars := request.Variables
	input, _ := vars["input"].(map[string]interface{})
	id, _ := vars["id"].(string)

	switch match[1] {
	case "CreateExemption":
		if refusal, refused := s.refuseUnknownFields("CreateExemptionInput", input); refused {
			return refusal, true
		}
		effect, ok := fakeExemptionEffects[fmt.Sprint(input["effect"])]
		if !ok {
			return graphqlError("Invalid effect"), true
		}
		reason, _ := input["reason"].(string)
		guardrails := fakeStrings(input["guardrails"])
		if strings.TrimSpace(reason) == "" || len(guardrails) == 0 {
			return graphqlError("An exemption needs a reason and at least one guardrail"), true
		}
		if input["resourceFilter"] == nil && input["resourceFilterId"] == nil {
			return graphqlError("An exemption needs a resource filter"), true
		}
		s.nextId++
		e := &fakeExemption{Id: fmt.Sprintf("exemption-%d", s.nextId), Effect: effect, Reason: reason, Guardrails: guardrails,
			Akas: []string{}, Tags: map[string]interface{}{}}
		if refusal := s.setFilter(e, input); refusal != "" {
			return graphqlError(refusal), true
		}
		e.Title = reason
		if title, ok := input["title"].(string); ok {
			e.Title = title
		}
		if description, ok := input["description"].(string); ok {
			e.Description = description
		}
		if expires, ok := input["expires"].(string); ok {
			stored, err := fakeExpiry(expires)
			if err != nil {
				return graphqlError(err.Error()), true
			}
			e.Expires = stored
		}
		if plan, ok := input["notificationPlanId"]; ok {
			if refusal := s.setNotificationPlan(e, plan); refusal != "" {
				return graphqlError(refusal), true
			}
		}
		if akas, ok := input["akas"]; ok {
			e.Akas = fakeStrings(akas)
		}
		if tags, ok := input["tags"].(map[string]interface{}); ok {
			e.Tags = tags
		}
		s.exemptions[e.Id] = e
		return data(map[string]interface{}{"exemption": map[string]interface{}{"turbot": map[string]interface{}{"id": e.Id}}}), true
	case "ReadExemption":
		if !s.supported && strings.Contains(request.Query, "notificationPlan") {
			return graphqlError("Cannot query field notificationPlan on type Exemption."), true
		}
		if s.exemptionReadError != "" {
			return graphqlError(s.exemptionReadError), true
		}
		e := s.exemptions[id]
		if e == nil {
			return data(map[string]interface{}{"exemption": nil}), true
		}
		all := []interface{}{}
		for _, guardrail := range e.Guardrails {
			all = append(all, guardrail)
		}
		saved := s.pageSize
		s.pageSize = s.guardrailPageSize
		items, next := s.page(all, vars["paging"])
		s.pageSize = saved
		return data(map[string]interface{}{"exemption": e.json(next, items)}), true
	case "UpdateExemption":
		if refusal, refused := s.refuseUnknownFields("UpdateExemptionInput", input); refused {
			return refusal, true
		}
		e := s.exemptions[fmt.Sprint(input["id"])]
		if e == nil {
			return graphqlError("Not Found: exemption"), true
		}
		if v, ok := input["effect"]; ok {
			effect, known := fakeExemptionEffects[fmt.Sprint(v)]
			if !known {
				return graphqlError("Invalid effect"), true
			}
			e.Effect = effect
		}
		if refusal := s.setFilter(e, input); refusal != "" {
			return graphqlError(refusal), true
		}
		if v, ok := input["guardrails"]; ok {
			guardrails := fakeStrings(v)
			if len(guardrails) == 0 {
				return graphqlError("An exemption needs at least one guardrail"), true
			}
			e.Guardrails = guardrails
		}
		if v, ok := input["reason"].(string); ok {
			e.Reason = v
		}
		if v, ok := input["title"].(string); ok {
			e.Title = v
		}
		if v, ok := input["description"]; ok {
			e.Description, _ = v.(string)
		}
		if v, ok := input["expires"]; ok {
			if v == nil {
				e.Expires = ""
			} else {
				stored, err := fakeExpiry(v.(string))
				if err != nil {
					return graphqlError(err.Error()), true
				}
				e.Expires = stored
			}
		}
		if v, ok := input["notificationPlanId"]; ok {
			if refusal := s.setNotificationPlan(e, v); refusal != "" {
				return graphqlError(refusal), true
			}
		}
		if v, ok := input["akas"]; ok {
			e.Akas = fakeStrings(v)
		}
		if tags, ok := input["tags"].(map[string]interface{}); ok {
			for key, value := range tags {
				if value == nil {
					delete(e.Tags, key)
				} else {
					e.Tags[key] = value
				}
			}
		}
		return data(map[string]interface{}{"exemption": map[string]interface{}{"turbot": map[string]interface{}{"id": e.Id}}}), true
	case "DeleteExemption":
		e := s.exemptions[id]
		switch {
		case e == nil:
			return graphqlError("Bad user input: no such exemption"), true
		case s.deleteRefusal != "":
			return graphqlError(s.deleteRefusal), true
		}
		delete(s.exemptions, id)
		return data(map[string]interface{}{"exemption": map[string]interface{}{"turbot": map[string]interface{}{"id": id}}}), true
	}
	return graphqlError("unknown operation " + match[1]), true
}

// addExemption puts an exemption on the server, as one made outside Terraform.
func (s *fakeExemptionServer) addExemption(e *fakeExemption) *fakeExemption {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Akas == nil {
		e.Akas = []string{}
	}
	if e.Tags == nil {
		e.Tags = map[string]interface{}{}
	}
	sort.Strings(e.Guardrails)
	s.exemptions[e.Id] = e
	return e
}

// only is the single exemption on the server, for the tests that made one through Terraform.
func (s *fakeExemptionServer) only(t *testing.T) *fakeExemption {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.exemptions) != 1 {
		t.Fatalf("the server holds %d exemptions, want 1", len(s.exemptions))
	}
	for _, e := range s.exemptions {
		return e
	}
	return nil
}
