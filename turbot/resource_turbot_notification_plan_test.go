package turbot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

const (
	testPlanRulesYaml = "- name: ops\n  kinds:\n    - episode\n  email:\n    to:\n      - ops@example.com\n"
	testPlanRulesJson = `[{"name":"ops","kinds":["episode"],"email":{"to":["ops@example.com"]}}]`
	// What a read keeps in state when the configuration holds no form to keep: JSON, keys sorted.
	testPlanRulesState = `[{"email":{"to":["ops@example.com"]},"kinds":["episode"],"name":"ops"}]`
	testPlanRules2     = `[{"name":"all","kinds":["episode","announcement"],"email":{"to":["all@example.com"]}}]`
)

func testPlanRaw(extra map[string]interface{}) map[string]interface{} {
	raw := map[string]interface{}{"kind": "guardrail", "title": "tf-acc-plan", "rules": testPlanRulesJson}
	for key, value := range extra {
		raw[key] = value
	}
	return raw
}

func testPlanRulesData() interface{} {
	var rules interface{}
	_ = json.Unmarshal([]byte(testPlanRulesJson), &rules)
	return rules
}

// testResourceUpdateData builds the ResourceData an Update sees: the old configuration as state,
// diffed against the new configuration.
func testResourceUpdateData(t *testing.T, r *schema.Resource, id string, oldRaw, newRaw map[string]interface{}) *schema.ResourceData {
	t.Helper()
	old := schema.TestResourceDataRaw(t, r.Schema, oldRaw)
	old.SetId(id)
	state := old.State()
	diff, err := r.Diff(state, terraform.NewResourceConfigRaw(newRaw), nil)
	if err != nil {
		t.Fatalf("diff: %s", err)
	}
	d, err := schema.InternalMap(r.Schema).Data(state, diff)
	if err != nil {
		t.Fatalf("data: %s", err)
	}
	return d
}

func testPlanDiff(t *testing.T, client *apiClient.Client, oldRaw, newRaw map[string]interface{}) (*terraform.InstanceDiff, error) {
	t.Helper()
	r := resourceTurbotNotificationPlan()
	var state *terraform.InstanceState
	if oldRaw != nil {
		old := schema.TestResourceDataRaw(t, r.Schema, oldRaw)
		old.SetId("plan-1")
		state = old.State()
	}
	var meta interface{}
	if client != nil {
		meta = client
	}
	return r.Diff(state, terraform.NewResourceConfigRaw(newRaw), meta)
}

func TestNotificationPlanCreateSendsOnlyWhatIsSet(t *testing.T) {
	for _, kind := range notificationPlanKinds {
		t.Run(kind, func(t *testing.T) {
			server := newFakeNotificationServer()
			d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"kind": kind}))

			if err := resourceTurbotNotificationPlanCreate(d, server.client(t)); err != nil {
				t.Fatal(err)
			}

			server.requireWrites(t, "CreateNotificationPlan")
			want := map[string]interface{}{"kind": kind, "title": "tf-acc-plan", "rules": testPlanRulesData()}
			if got := server.inputOf("CreateNotificationPlan"); !reflect.DeepEqual(got, want) {
				t.Fatalf("the create sent %#v, want %#v", got, want)
			}
			if d.Id() != "plan-1" || d.Get("kind") != kind || d.Get("is_default").(bool) {
				t.Fatalf("state is id %q kind %v default %v", d.Id(), d.Get("kind"), d.Get("is_default"))
			}
			// Reminders were left out, so the server stored the shipped tiers, and they read as left out.
			if d.Get("reminders") != "" {
				t.Fatalf("reminders read back as %q", d.Get("reminders"))
			}
		})
	}
}

func TestNotificationPlanCreateSendsDescriptionAndReminders(t *testing.T) {
	server := newFakeNotificationServer()
	reminders := `[{"waitAtLeast":"2d","warnBefore":"5d"}]`
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"description": "Pages the on-call", "reminders": reminders}))

	if err := resourceTurbotNotificationPlanCreate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	input := server.inputOf("CreateNotificationPlan")
	if input["description"] != "Pages the on-call" || !reflect.DeepEqual(input["reminders"], []interface{}{map[string]interface{}{"waitAtLeast": "2d", "warnBefore": "5d"}}) {
		t.Fatalf("the create sent %#v", input)
	}
	if d.Get("reminders") != reminders {
		t.Fatalf("reminders in state: %q", d.Get("reminders"))
	}
}

func TestNotificationPlanCreateWithEmptyRemindersSendsAnEmptyList(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"reminders": "[]"}))

	if err := resourceTurbotNotificationPlanCreate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(server.inputOf("CreateNotificationPlan")["reminders"])
	if string(body) != "[]" {
		t.Fatalf("reminders must be sent as [], which turns them off, got %s", body)
	}
	if d.Get("reminders") != "[]" {
		t.Fatalf("reminders in state: %q", d.Get("reminders"))
	}
}

func TestNotificationPlanCreateAsDefaultMakesItTheDefault(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"is_default": true}))

	if err := resourceTurbotNotificationPlanCreate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "CreateNotificationPlan", "MakeNotificationPlanDefault")
	if got := server.variablesOf("MakeNotificationPlanDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "plan-1"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if !d.Get("is_default").(bool) || server.plans["builtin-guardrail"].IsDefault {
		t.Fatal("the plan is the default of its kind, and the built-in plan no longer is")
	}
	if !server.plans["builtin-workspace"].IsDefault {
		t.Fatal("the default of the other kind must not move")
	}
}

func TestNotificationPlanCreateWithBadRulesSendsNothing(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"rules": "name: ops"}))

	err := resourceTurbotNotificationPlanCreate(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "rules must be a list") {
		t.Fatalf("expected the refusal, got %v", err)
	}
	server.requireWrites(t)
}

func TestNotificationPlanReadSetsState(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "workspace", Title: "ops plan", Description: "d", IsDefault: true, Akas: []string{"ops-plan"}, Rules: testPlanRulesData()})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, map[string]interface{}{})
	d.SetId("plan-1")

	if err := resourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
	if got := server.variablesOf("ReadNotificationPlan", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "plan-1"}) {
		t.Fatalf("the read sent %#v", got)
	}
	for key, want := range map[string]interface{}{"kind": "workspace", "title": "ops plan", "description": "d", "is_default": true, "rules": testPlanRulesState, "reminders": ""} {
		if got := d.Get(key); got != want {
			t.Errorf("%s: got %#v, want %#v", key, got, want)
		}
	}
	if got := d.Get("akas").([]interface{}); !reflect.DeepEqual(got, []interface{}{"ops-plan"}) {
		t.Errorf("akas: %v", got)
	}
}

// Rules and reminders are data: the same data written as YAML or as JSON, in any layout, is no change.
func TestNotificationPlanRulesAsYamlAndJsonShowNoChange(t *testing.T) {
	for name, config := range map[string]string{"yaml": testPlanRulesYaml, "json": testPlanRulesJson, "json laid out": "[\n  {\n    \"kinds\": [\"episode\"], \"name\": \"ops\",\n    \"email\": {\"to\": [\"ops@example.com\"]}\n  }\n]\n"} {
		t.Run(name, func(t *testing.T) {
			server := newFakeNotificationServer()
			server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
			r := resourceTurbotNotificationPlan()
			d := r.Data(nil)
			d.SetId("plan-1")
			imported, err := resourceTurbotNotificationPlanImport(d, server.client(t))
			if err != nil {
				t.Fatal(err)
			}

			diff, err := r.Diff(imported[0].State(), terraform.NewResourceConfigRaw(testPlanRaw(map[string]interface{}{"rules": config})), nil)

			if err != nil {
				t.Fatal(err)
			}
			if diff != nil && !diff.Empty() {
				t.Fatalf("the same data is no change, got %v", diff)
			}
		})
	}
}

func TestNotificationPlanReadKeepsTheConfiguredFormOfRules(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"rules": testPlanRulesYaml}))
	d.SetId("plan-1")

	if err := resourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Get("rules") != testPlanRulesYaml {
		t.Fatalf("rules in state: %q", d.Get("rules"))
	}
}

func TestNotificationPlanRulesThatDifferAreAChange(t *testing.T) {
	diff, err := testPlanDiff(t, nil, testPlanRaw(nil), testPlanRaw(map[string]interface{}{"rules": testPlanRules2}))

	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || diff.Attributes["rules"] == nil || diff.RequiresNew() {
		t.Fatalf("expected an in place change to rules, got %v", diff)
	}
}

func TestNotificationPlanTitleTrimmedByTheServerIsNoChange(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Description: "about", Rules: testPlanRulesData()})
	r := resourceTurbotNotificationPlan()
	d := r.Data(nil)
	d.SetId("plan-1")
	imported, err := resourceTurbotNotificationPlanImport(d, server.client(t))
	if err != nil {
		t.Fatal(err)
	}

	diff, err := r.Diff(imported[0].State(), terraform.NewResourceConfigRaw(testPlanRaw(map[string]interface{}{"title": "  tf-acc-plan ", "description": "about\n"})), nil)

	if err != nil {
		t.Fatal(err)
	}
	if diff != nil && !diff.Empty() {
		t.Fatalf("a difference only in the spaces at either end is no change, got %v", diff)
	}
}

// A schedule equal to the shipped tiers reads as left out. One the configuration spells out stays.
func TestNotificationPlanRemindersEqualToTheShippedTiers(t *testing.T) {
	shipped := `[{"waitAtLeast":"1d","warnBefore":"3d"},{"waitAtLeast":"7d","warnBefore":"14d"}]`
	for name, config := range map[string]string{"left out": "", "spelled out": "- waitAtLeast: 1d\n  warnBefore: 3d\n- waitAtLeast: 7d\n  warnBefore: 14d\n"} {
		t.Run(name, func(t *testing.T) {
			server := newFakeNotificationServer()
			server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData(), Reminders: shippedReminders})
			raw := testPlanRaw(nil)
			if config != "" {
				raw["reminders"] = config
			}
			d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, raw)
			d.SetId("plan-1")

			if err := resourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
				t.Fatal(err)
			}

			if got := d.Get("reminders"); got != config {
				t.Fatalf("reminders in state %q, want %q (the shipped tiers are %s)", got, config, shipped)
			}
		})
	}
}

func TestNotificationPlanRemindersThatDifferFromTheShippedTiersAreKept(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData(), Reminders: []interface{}{}})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-1")

	if err := resourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Get("reminders") != "[]" {
		t.Fatalf("reminders turned off must read as [], got %q", d.Get("reminders"))
	}
}

func TestNotificationPlanReadGoneRemovesItFromState(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-9")

	if err := resourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Id() != "" {
		t.Fatalf("a plan deleted outside Terraform is dropped from state, so it is planned for creation, got id %q", d.Id())
	}
}

func TestNotificationPlanFailedReadKeepsItInState(t *testing.T) {
	server := newFakeNotificationServer()
	server.readError = "Not Found: something that looks like a gone plan"
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-1")

	err := resourceTurbotNotificationPlanRead(d, server.client(t))

	if err == nil {
		t.Fatal("expected the failure")
	}
	if d.Id() != "plan-1" {
		t.Fatalf("a failed read never drops a plan from state, got id %q", d.Id())
	}
}

func TestNotificationPlanUpdateSendsOnlyWhatChanged(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Description: "old", Rules: testPlanRulesData()})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1",
		testPlanRaw(map[string]interface{}{"description": "old"}),
		testPlanRaw(map[string]interface{}{"description": "old", "title": "tf-acc-plan-renamed", "rules": testPlanRules2}))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "UpdateNotificationPlan")
	var rules interface{}
	_ = json.Unmarshal([]byte(testPlanRules2), &rules)
	want := map[string]interface{}{"id": "plan-1", "title": "tf-acc-plan-renamed", "rules": rules}
	if got := server.inputOf("UpdateNotificationPlan"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the update sent %#v, want %#v", got, want)
	}
	if d.Get("title") != "tf-acc-plan-renamed" {
		t.Fatalf("title in state: %v", d.Get("title"))
	}
}

func TestNotificationPlanUpdateRemovedDescriptionSendsNull(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Description: "old", Rules: testPlanRulesData()})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1", testPlanRaw(map[string]interface{}{"description": "old"}), testPlanRaw(nil))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	got := server.inputOf("UpdateNotificationPlan")
	if v, ok := got["description"]; !ok || v != nil || len(got) != 2 {
		t.Fatalf("removing the description must send null, nothing else, got %#v", got)
	}
	if d.Get("description") != "" {
		t.Fatalf("description in state: %q", d.Get("description"))
	}
}

func TestNotificationPlanUpdateRemovedRemindersPutsTheShippedScheduleBack(t *testing.T) {
	server := newFakeNotificationServer()
	custom := []interface{}{map[string]interface{}{"waitAtLeast": "2d", "warnBefore": "5d"}}
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData(), Reminders: custom})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1",
		testPlanRaw(map[string]interface{}{"reminders": `[{"waitAtLeast":"2d","warnBefore":"5d"}]`}), testPlanRaw(nil))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	got := server.inputOf("UpdateNotificationPlan")
	if v, ok := got["reminders"]; !ok || v != nil || len(got) != 2 {
		t.Fatalf("removing reminders must send null, nothing else, got %#v", got)
	}
	if !reflect.DeepEqual(server.plans["plan-1"].Reminders, shippedReminders) {
		t.Fatalf("the server holds %v", server.plans["plan-1"].Reminders)
	}
	if d.Get("reminders") != "" {
		t.Fatalf("reminders in state: %q", d.Get("reminders"))
	}
}

func TestNotificationPlanUpdateEmptyRemindersTurnsThemOff(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1", testPlanRaw(nil), testPlanRaw(map[string]interface{}{"reminders": "[]"}))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(server.inputOf("UpdateNotificationPlan"))
	if string(body) != `{"id":"plan-1","reminders":[]}` {
		t.Fatalf("the update sent %s", body)
	}
}

func TestNotificationPlanUpdateNeverSendsKindOrVersionId(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1", testPlanRaw(nil), testPlanRaw(map[string]interface{}{"title": "renamed", "description": "x"}))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	for _, banned := range []string{"kind", "akas", "tags", "versionId"} {
		if _, ok := server.inputOf("UpdateNotificationPlan")[banned]; ok {
			t.Fatalf("the update input has no %s", banned)
		}
	}
}

func TestNotificationPlanUpdateNothingChangedSendsNoWrite(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1", testPlanRaw(nil), testPlanRaw(nil))

	if err := resourceTurbotNotificationPlanUpdate(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
}

func TestNotificationPlanMakeDefaultAndUndoIt(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "workspace", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	client := server.client(t)
	r := resourceTurbotNotificationPlan()
	base := testPlanRaw(map[string]interface{}{"kind": "workspace"})
	withDefault := testPlanRaw(map[string]interface{}{"kind": "workspace", "is_default": true})

	on := testResourceUpdateData(t, r, "plan-1", base, withDefault)
	if err := resourceTurbotNotificationPlanUpdate(on, client); err != nil {
		t.Fatal(err)
	}
	if !server.plans["plan-1"].IsDefault || server.plans["builtin-workspace"].IsDefault {
		t.Fatal("the plan must be the default of the workspace kind")
	}
	server.requireWrites(t, "MakeNotificationPlanDefault")
	if got := server.variablesOf("MakeNotificationPlanDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "plan-1"}) {
		t.Fatalf("make default sent %#v", got)
	}

	server.reset()
	off := testResourceUpdateData(t, r, "plan-1", withDefault, base)
	if err := resourceTurbotNotificationPlanUpdate(off, client); err != nil {
		t.Fatal(err)
	}
	// The built-in plan of the plan's kind is the default again, named by its aka.
	server.requireWrites(t, "MakeNotificationPlanDefault")
	if got := server.variablesOf("MakeNotificationPlanDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "turbot://notificationPlan/workspace"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if server.plans["plan-1"].IsDefault || !server.plans["builtin-workspace"].IsDefault {
		t.Fatal("the built-in plan must be the default again")
	}
	if off.Get("is_default").(bool) {
		t.Fatal("is_default must read back false")
	}
}

// Removing is_default restores the built-in default only while this plan is still the default.
func TestNotificationPlanRemovedDefaultLeavesAnotherDefaultAlone(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	server.addPlan(&fakePlan{Id: "plan-2", Kind: "guardrail", Title: "someone else's", Rules: testPlanRulesData()})
	client := server.client(t)
	if err := client.MakeNotificationPlanDefault("plan-2"); err != nil {
		t.Fatal(err)
	}
	server.reset()
	d := testResourceUpdateData(t, resourceTurbotNotificationPlan(), "plan-1", testPlanRaw(map[string]interface{}{"is_default": true}), testPlanRaw(nil))

	if err := resourceTurbotNotificationPlanUpdate(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t)
	if !server.plans["plan-2"].IsDefault {
		t.Fatal("another plan's default stands")
	}
}

func TestNotificationPlanDeleteOfTheDefaultRestoresTheBuiltInFirst(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	client := server.client(t)
	if err := client.MakeNotificationPlanDefault("plan-1"); err != nil {
		t.Fatal(err)
	}
	server.reset()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(map[string]interface{}{"is_default": true}))
	d.SetId("plan-1")

	if err := resourceTurbotNotificationPlanDelete(d, client); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "MakeNotificationPlanDefault", "DeleteNotificationPlan")
	if got := server.variablesOf("MakeNotificationPlanDefault", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "turbot://notificationPlan/guardrail"}) {
		t.Fatalf("make default sent %#v", got)
	}
	if got := server.variablesOf("DeleteNotificationPlan", 0); !reflect.DeepEqual(got, map[string]interface{}{"id": "plan-1"}) {
		t.Fatalf("delete sent %#v", got)
	}
	if d.Id() != "" || server.plans["plan-1"] != nil || !server.plans["builtin-guardrail"].IsDefault {
		t.Fatal("the plan is gone and the built-in plan is the default")
	}
}

func TestNotificationPlanDeleteOfAPlanThatIsNotTheDefaultOnlyDeletes(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-1")

	if err := resourceTurbotNotificationPlanDelete(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	server.requireWrites(t, "DeleteNotificationPlan")
	if d.Id() != "" {
		t.Fatalf("id %q", d.Id())
	}
}

func TestNotificationPlanDeleteOfAPlanAlreadyGoneSucceeds(t *testing.T) {
	server := newFakeNotificationServer()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-9")

	if err := resourceTurbotNotificationPlanDelete(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Id() != "" {
		t.Fatalf("id %q", d.Id())
	}
}

// The delete is answered with an error for a missing plan too: the read after it tells the two apart.
func TestNotificationPlanDeleteRacedByAnotherDeleteSucceeds(t *testing.T) {
	server := newFakeNotificationServer()
	client := server.client(t)

	if err := client.DeleteNotificationPlan("plan-9"); err != nil {
		t.Fatalf("a plan already gone counts as deleted: %s", err)
	}
}

func TestNotificationPlanDeleteRefusedWhileInUseSaysSoInTheServersWords(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "tf-acc-plan", Rules: testPlanRulesData()})
	server.inUse["plan-1"] = true
	client := server.client(t)
	if err := client.MakeNotificationPlanDefault("plan-1"); err != nil {
		t.Fatal(err)
	}
	server.reset()
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	d.SetId("plan-1")

	err := resourceTurbotNotificationPlanDelete(d, client)

	if err == nil || !strings.Contains(err.Error(), "used by 2 guardrails and cannot be deleted") {
		t.Fatalf("expected the server's refusal, got %v", err)
	}
	if d.Id() != "plan-1" {
		t.Fatal("a refused delete keeps the plan in state")
	}
	// The built-in plan was made the default to let the delete through, and the refusal puts the plan back.
	server.requireWrites(t, "MakeNotificationPlanDefault", "DeleteNotificationPlan", "MakeNotificationPlanDefault")
	if !server.plans["plan-1"].IsDefault {
		t.Fatal("a refused destroy changes nothing: the plan is still the default")
	}
}

func TestNotificationPlanImport(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "workspace", Title: "tf-acc-plan", Description: "d", IsDefault: true, Rules: testPlanRulesData()})
	d := resourceTurbotNotificationPlan().Data(nil)
	d.SetId("plan-1")

	imported, err := resourceTurbotNotificationPlanImport(d, server.client(t))

	if err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t)
	if len(imported) != 1 || imported[0].Id() != "plan-1" || imported[0].Get("kind") != "workspace" || imported[0].Get("rules") != testPlanRulesState {
		t.Fatalf("imported %v", imported)
	}
}

func TestNotificationPlanImportByAkaStoresTheId(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "workspace", Title: "tf-acc-plan", Akas: []string{"my-plan"}, Rules: testPlanRulesData()})
	d := resourceTurbotNotificationPlan().Data(nil)
	d.SetId("my-plan")

	imported, err := resourceTurbotNotificationPlanImport(d, server.client(t))

	if err != nil {
		t.Fatal(err)
	}
	if imported[0].Id() != "plan-1" {
		t.Fatalf("the id in state is %q", imported[0].Id())
	}
}

func TestNotificationPlanImportOfABuiltInPlanIsRefused(t *testing.T) {
	for _, id := range []string{"builtin-guardrail", "turbot://notificationPlan/workspace"} {
		t.Run(id, func(t *testing.T) {
			server := newFakeNotificationServer()
			d := resourceTurbotNotificationPlan().Data(nil)
			d.SetId(id)

			_, err := resourceTurbotNotificationPlanImport(d, server.client(t))

			if err == nil || !strings.Contains(err.Error(), "built in") || !strings.Contains(err.Error(), "turbot_notification_plan data source") || !strings.Contains(err.Error(), "turbot://notificationPlan/") {
				t.Fatalf("expected a refusal that says how to read it instead, got %v", err)
			}
		})
	}
}

func TestNotificationPlanImportOfAMissingPlanFails(t *testing.T) {
	server := newFakeNotificationServer()
	d := resourceTurbotNotificationPlan().Data(nil)
	d.SetId("plan-9")

	if _, err := resourceTurbotNotificationPlanImport(d, server.client(t)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("got %v", err)
	}
}

func TestNotificationPlanKindChangeIsRefusedAtPlanAndNothingIsReplaced(t *testing.T) {
	server := newFakeNotificationServer()

	for _, client := range []*apiClient.Client{nil, server.client(t)} {
		diff, err := testPlanDiff(t, client, testPlanRaw(nil), testPlanRaw(map[string]interface{}{"kind": "workspace"}))

		if err == nil || !strings.Contains(err.Error(), "Make a new `turbot_notification_plan` instead") {
			t.Fatalf("expected the refusal, got %v (diff %v)", err, diff)
		}
	}
}

func TestNotificationPlanKindIsCheckedAtPlan(t *testing.T) {
	_, errs := resourceTurbotNotificationPlan().Validate(terraform.NewResourceConfigRaw(testPlanRaw(map[string]interface{}{"kind": "account"})))

	if len(errs) == 0 || !strings.Contains(errs[0].Error(), "workspace, guardrail") {
		t.Fatalf("expected an error naming the kinds, got %v", errs)
	}
}

func TestNotificationPlanFieldsAreCheckedAtPlan(t *testing.T) {
	long := strings.Repeat("a", 65)
	cases := map[string]struct {
		raw     map[string]interface{}
		message string
	}{
		"title of 64":              {testPlanRaw(map[string]interface{}{"title": strings.Repeat("a", 64)}), ""},
		"title of 65":              {testPlanRaw(map[string]interface{}{"title": long}), "at most 64"},
		"title of 64 and spaces":   {testPlanRaw(map[string]interface{}{"title": " " + strings.Repeat("a", 64) + " "}), ""},
		"blank title":              {testPlanRaw(map[string]interface{}{"title": "   "}), "cannot be empty"},
		"description of 1024":      {testPlanRaw(map[string]interface{}{"description": strings.Repeat("d", 1024)}), ""},
		"description of 1025":      {testPlanRaw(map[string]interface{}{"description": strings.Repeat("d", 1025)}), "at most 1024"},
		"rules that are an object": {testPlanRaw(map[string]interface{}{"rules": `{"name":"x"}`}), "rules must be a list"},
		"rules that are not data":  {testPlanRaw(map[string]interface{}{"rules": "[unclosed"}), "rules"},
		"reminders that are text":  {testPlanRaw(map[string]interface{}{"reminders": "weekly"}), "reminders must be a list"},
		"reminders as yaml":        {testPlanRaw(map[string]interface{}{"reminders": "- waitAtLeast: 1d\n  warnBefore: 2d\n"}), ""},
		"no rules":                 {map[string]interface{}{"kind": "guardrail", "title": "t"}, "rules"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, errs := resourceTurbotNotificationPlan().Validate(terraform.NewResourceConfigRaw(c.raw))

			if c.message == "" && len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if c.message != "" && (len(errs) == 0 || !strings.Contains(errs[0].Error(), c.message)) {
				t.Fatalf("expected an error with %q, got %v", c.message, errs)
			}
		})
	}
}

func TestNotificationPlanRemovingRemindersAndDefaultUpdatesInPlace(t *testing.T) {
	oldRaw := testPlanRaw(map[string]interface{}{"reminders": "[]", "is_default": true, "description": "d"})

	diff, err := testPlanDiff(t, nil, oldRaw, testPlanRaw(nil))

	if err != nil {
		t.Fatal(err)
	}
	if diff == nil || diff.Empty() || diff.RequiresNew() {
		t.Fatalf("expected an in place update, got %v", diff)
	}
}

func TestNotificationPlanRefusedOnAServerWithoutPlans(t *testing.T) {
	server := newFakeNotificationServer()
	server.supported = false
	server.version = "5.62.0"
	client := server.client(t)

	_, planErr := testPlanDiff(t, client, nil, testPlanRaw(nil))
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	applyErr := resourceTurbotNotificationPlanCreate(d, client)

	for name, err := range map[string]error{"plan": planErr, "apply": applyErr} {
		want := "turbot_notification_plan needs Guardrails 5.63 or later. This workspace runs 5.62.0, whose API has no notification plans."
		if err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", name, err, want)
		}
	}
	server.requireWrites(t)
}

func TestNotificationPlanRefusedWhileThePreviewIsOff(t *testing.T) {
	server := newFakeNotificationServer()
	server.previewOn = false
	client := server.client(t)

	_, planErr := testPlanDiff(t, client, nil, testPlanRaw(nil))
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
	applyErr := resourceTurbotNotificationPlanCreate(d, client)

	for name, err := range map[string]error{"plan": planErr, "apply": applyErr} {
		if err == nil || err.Error() != apiClient.NotificationsPreviewOffMessage {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	if !strings.Contains(apiClient.NotificationsPreviewOffMessage, "feature flag NOTIFICATIONS_V2") || !strings.Contains(apiClient.NotificationsPreviewOffMessage, "run terraform plan again") {
		t.Fatalf("the message: %s", apiClient.NotificationsPreviewOffMessage)
	}
	server.requireWrites(t)
}

// A server that refuses in its own words, because the preview went off after the plan, is said in
// the provider's words.
func TestNotificationPlanServersOwnRefusalForThePreviewIsRewritten(t *testing.T) {
	server := newFakeNotificationServer()
	client := server.client(t)
	if err := client.RequireNotificationPlans("turbot_notification_plan"); err != nil {
		t.Fatal(err)
	}
	server.previewOn = false
	d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))

	err := resourceTurbotNotificationPlanCreate(d, client)

	if err == nil || err.Error() != apiClient.NotificationsPreviewOffMessage {
		t.Fatalf("got %v", err)
	}
}

func TestNotificationChecksAskTheServerOncePerRun(t *testing.T) {
	server := newFakeNotificationServer()
	client := server.client(t)

	for i := 0; i < 4; i++ {
		if _, err := testPlanDiff(t, client, nil, testPlanRaw(nil)); err != nil {
			t.Fatal(err)
		}
		if _, err := testTemplateDiff(t, client, nil, testTemplateRaw(nil)); err != nil {
			t.Fatal(err)
		}
	}

	// One question for each of the four input types, and one for the flag, however many plans.
	if got := server.count("InputFields"); got != 4 {
		t.Fatalf("expected 4 introspection requests, got %d", got)
	}
	if got := server.count("FeatureFlag"); got != 1 {
		t.Fatalf("expected 1 feature flag request, got %d", got)
	}
}

func TestNotificationPreviewCheckIsNotKeptWhenTheReadFails(t *testing.T) {
	server := newFakeNotificationServer()
	server.flagError = "temporary failure"
	client := server.client(t)

	if err := client.RequireNotificationPlans("turbot_notification_plan"); err == nil {
		t.Fatal("expected the failure")
	}
	server.flagError = ""
	if err := client.RequireNotificationPlans("turbot_notification_plan"); err != nil {
		t.Fatalf("a failed read of the flag is asked again: %s", err)
	}
}

func TestNotificationPlanDataSourceFindsByIdByAkaAndByTitle(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "Ops plan", Description: "d", Akas: []string{"ops"}, Rules: testPlanRulesData()})
	server.addPlan(&fakePlan{Id: "plan-2", Kind: "workspace", Title: "Ops plan extended", Rules: testPlanRulesData()})
	client := server.client(t)
	cases := map[string]struct {
		raw     map[string]interface{}
		wantId  string
		builtIn bool
	}{
		"id":                {map[string]interface{}{"id": "plan-1"}, "plan-1", false},
		"aka":               {map[string]interface{}{"id": "ops"}, "plan-1", false},
		"built-in aka":      {map[string]interface{}{"id": "turbot://notificationPlan/guardrail"}, "builtin-guardrail", true},
		"title":             {map[string]interface{}{"title": "Ops plan"}, "plan-1", false},
		"title with spaces": {map[string]interface{}{"title": " Ops plan "}, "plan-1", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationPlan().Schema, c.raw)

			if err := dataSourceTurbotNotificationPlanRead(d, client); err != nil {
				t.Fatal(err)
			}

			if d.Id() != c.wantId || d.Get("built_in").(bool) != c.builtIn {
				t.Fatalf("found %q, built in %v", d.Id(), d.Get("built_in"))
			}
			for _, key := range []string{"kind", "title", "is_default"} {
				if d.Get(key) == nil {
					t.Errorf("%s is not set", key)
				}
			}
			if !strings.Contains(d.Get("rules").(string), "ops") && c.wantId == "plan-1" {
				t.Errorf("rules: %q", d.Get("rules"))
			}
		})
	}
	server.requireWrites(t)
}

func TestNotificationPlanDataSourceExportsEveryAttribute(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "workspace", Title: "Ops plan", Description: "about", IsDefault: true, Akas: []string{"ops"}, Rules: testPlanRulesData()})
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationPlan().Schema, map[string]interface{}{"id": "ops"})

	if err := dataSourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	want := map[string]interface{}{"kind": "workspace", "title": "Ops plan", "description": "about", "is_default": true, "built_in": false, "rules": testPlanRulesState}
	for key, value := range want {
		if got := d.Get(key); got != value {
			t.Errorf("%s: got %#v, want %#v", key, got, value)
		}
	}
	if reminders := d.Get("reminders").(string); !strings.Contains(reminders, "waitAtLeast") {
		t.Errorf("reminders: %q", reminders)
	}
	if got := d.Get("akas").([]interface{}); !reflect.DeepEqual(got, []interface{}{"ops"}) {
		t.Errorf("akas: %v", got)
	}
}

func TestNotificationPlanDataSourceSaysHowManyMatched(t *testing.T) {
	server := newFakeNotificationServer()
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "Twin", Rules: testPlanRulesData()})
	server.addPlan(&fakePlan{Id: "plan-2", Kind: "workspace", Title: "Twin", Rules: testPlanRulesData()})
	server.addPlan(&fakePlan{Id: "plan-3", Kind: "workspace", Title: "Twin plus", Rules: testPlanRulesData()})
	client := server.client(t)
	cases := map[string]struct {
		raw  map[string]interface{}
		want string
	}{
		"two titles":        {map[string]interface{}{"title": "Twin"}, "2 notification plans matched the title"},
		"no title":          {map[string]interface{}{"title": "Nothing"}, "0 notification plans matched the title"},
		"a title in part":   {map[string]interface{}{"title": "Twi"}, "0 notification plans matched the title"},
		"a title by case":   {map[string]interface{}{"title": "twin"}, "0 notification plans matched the title"},
		"no such id":        {map[string]interface{}{"id": "plan-9"}, "0 notification plans matched the id or aka"},
		"neither id nor it": {map[string]interface{}{}, "set id"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationPlan().Schema, c.raw)

			err := dataSourceTurbotNotificationPlanRead(d, client)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			if d.Id() != "" {
				t.Fatalf("no object is chosen, got id %q", d.Id())
			}
		})
	}
}

func TestNotificationPlanDataSourceReadsEveryPageOfPlans(t *testing.T) {
	server := newFakeNotificationServer()
	server.pageSize = 1
	server.addPlan(&fakePlan{Id: "plan-1", Kind: "guardrail", Title: "Zed", Rules: testPlanRulesData()})
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationPlan().Schema, map[string]interface{}{"title": "Zed"})

	if err := dataSourceTurbotNotificationPlanRead(d, server.client(t)); err != nil {
		t.Fatal(err)
	}

	if d.Id() != "plan-1" || server.count("ListNotificationPlans") < 3 {
		t.Fatalf("found %q in %d pages", d.Id(), server.count("ListNotificationPlans"))
	}
}

func TestNotificationPlanDataSourceRefusedOnAnOldServer(t *testing.T) {
	server := newFakeNotificationServer()
	server.supported = false
	d := schema.TestResourceDataRaw(t, dataSourceTurbotNotificationPlan().Schema, map[string]interface{}{"id": "plan-1"})

	err := dataSourceTurbotNotificationPlanRead(d, server.client(t))

	if err == nil || !strings.Contains(err.Error(), "needs Guardrails 5.63 or later") {
		t.Fatalf("got %v", err)
	}
}

func TestNotificationPlanIsRegisteredWithItsDataSource(t *testing.T) {
	provider := Provider().(*schema.Provider)

	for _, name := range []string{"turbot_notification_plan", "turbot_notification_template"} {
		if provider.ResourcesMap[name] == nil || provider.DataSourcesMap[name] == nil {
			t.Fatalf("%s must be a resource and a data source", name)
		}
	}
	if err := provider.InternalValidate(); err != nil {
		t.Fatal(err)
	}
}

// A plan already in state, refreshed on a server that has lost its plans or its preview, is told so
// in the provider's words, and stays in state.
func TestNotificationPlanReadAndImportOnAnUnsupportedServerSaySoAndKeepState(t *testing.T) {
	for name, setup := range map[string]struct {
		configure func(*fakeNotificationServer)
		want      string
	}{
		"no plans in the API": {func(s *fakeNotificationServer) { s.supported = false; s.version = "5.62.0" }, "turbot_notification_plan needs Guardrails 5.63 or later. This workspace runs 5.62.0, whose API has no notification plans."},
		"preview off":         {func(s *fakeNotificationServer) { s.previewOn = false }, apiClient.NotificationsPreviewOffMessage},
	} {
		t.Run(name, func(t *testing.T) {
			server := newFakeNotificationServer()
			setup.configure(server)
			client := server.client(t)
			d := schema.TestResourceDataRaw(t, resourceTurbotNotificationPlan().Schema, testPlanRaw(nil))
			d.SetId("plan-1")

			readErr := resourceTurbotNotificationPlanRead(d, client)
			_, importErr := resourceTurbotNotificationPlanImport(d, client)

			for what, err := range map[string]error{"read": readErr, "import": importErr} {
				if err == nil || err.Error() != setup.want {
					t.Fatalf("%s: got %v, want %q", what, err, setup.want)
				}
			}
			if d.Id() != "plan-1" {
				t.Fatalf("a refused refresh never drops a plan from state, got id %q", d.Id())
			}
		})
	}
}
