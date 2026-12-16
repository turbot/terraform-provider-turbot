package turbot

import (
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

// The lifecycle tests of turbot_guardrail's notification_plan_id and severity: create, read, update, delete and import,
// against a Guardrails API in memory (fake_guardrail_plan_server_test.go). Each checks the operation the provider sent
// and the variables of it, and that the next plan shows no change.

func guardrailPlanDriver(t *testing.T, s *fakeGuardrailPlanServer) *lifecycleDriver {
	t.Helper()
	client := s.client(t)
	p := Provider().(*schema.Provider)
	p.ConfigureFunc = func(*schema.ResourceData) (interface{}, error) { return client, nil }
	if err := p.Configure(terraform.NewResourceConfigRaw(nil)); err != nil {
		t.Fatalf("configuring the provider: %s", err)
	}
	return &lifecycleDriver{t: t, p: p, info: &terraform.InstanceInfo{Type: "turbot_guardrail"}}
}

// guardrailArgs is the configuration of a guardrail with these arguments added.
func guardrailArgs(severity, plan string) map[string]interface{} {
	extra := map[string]interface{}{}
	if severity != "" {
		extra["severity"] = severity
	}
	if plan != "" {
		extra["notification_plan_id"] = plan
	}
	return testGuardrailRaw(extra)
}

// update plans and applies a change to a guardrail that exists.
func (d *lifecycleDriver) update(state *terraform.InstanceState, args map[string]interface{}) *terraform.InstanceState {
	d.t.Helper()
	diff := d.plan(state, args)
	if diff == nil || diff.RequiresNew() {
		d.t.Fatalf("expected an update in place, got %v", diff)
	}
	next, err := d.p.Apply(d.info, state, diff)
	if err != nil {
		d.t.Fatalf("applying: %s", err)
	}
	return next
}

// requireSettled refreshes the guardrail and plans the same configuration again: nothing may change.
func (d *lifecycleDriver) requireSettled(state *terraform.InstanceState, args map[string]interface{}) *terraform.InstanceState {
	d.t.Helper()
	refreshed, err := d.refresh(state)
	if err != nil {
		d.t.Fatalf("refreshing: %s", err)
	}
	if changed := plannedArguments(d.plan(refreshed, args)); len(changed) != 0 {
		d.t.Fatalf("the next plan changes %v", changed)
	}
	return refreshed
}

func (s *fakeGuardrailPlanServer) requireWrites(t *testing.T, want ...string) {
	t.Helper()
	for _, request := range s.requests {
		for _, generic := range []string{"createResource", "updateResource", "putResource", "deleteResource"} {
			if strings.Contains(request.Query, generic) {
				t.Fatalf("the guardrail was written with %s", generic)
			}
		}
	}
	if got := s.mutations(); !reflect.DeepEqual(got, append([]string(nil), want...)) && !(len(got) == 0 && len(want) == 0) {
		t.Fatalf("writes sent %v, want %v", got, want)
	}
}

func requireVariables(t *testing.T, got map[string]interface{}, want map[string]interface{}) {
	t.Helper()
	if !jsonEqual(got, want) {
		t.Fatalf("sent\n%s\nwant\n%s", prettyJSON(got), prettyJSON(want))
	}
}

func baseCreateVariables() map[string]interface{} {
	return map[string]interface{}{
		"type": testGuardrailEncryptionType, "title": "tf-acc-unit", "mode": map[string]interface{}{"value": "Check"},
		"accountFilter": "title:tf-acc-no-such-account", "resourceFilter": "$.Name:tf-acc-no-such-bucket",
	}
}

func with2(base map[string]interface{}, extra map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// Create sends the severity and the plan the configuration sets, and nothing else changes in the input. Each level is
// accepted, and the plan is named by its id or by the built-in guardrail plan's aka.
func TestGuardrailCreateSendsSeverityAndPlan(t *testing.T) {
	for _, level := range apiClient.GuardrailSeverities {
		for name, plan := range map[string]string{"id": testGuardrailPlanA, "aka": "plan-a-aka", "built-in aka": testGuardrailBuiltInAka} {
			t.Run(level+" "+name, func(t *testing.T) {
				server := newFakeGuardrailPlanServer()
				d := guardrailPlanDriver(t, server)
				args := guardrailArgs(level, plan)

				state, err := d.create(args)

				if err != nil {
					t.Fatal(err)
				}
				server.requireWrites(t, "CreateGuardrail")
				requireVariables(t, server.writes("CreateGuardrail")[0], with2(baseCreateVariables(), map[string]interface{}{"severity": level, "notificationPlanId": plan}))
				if state.Attributes["severity"] != level || state.Attributes["notification_plan_id"] != plan {
					t.Fatalf("state holds severity %q and plan %q, want %q and %q", state.Attributes["severity"], state.Attributes["notification_plan_id"], level, plan)
				}
				d.requireSettled(state, args)
			})
		}
	}
}

// Only one of the two set sends only that one.
func TestGuardrailCreateSendsOnlyWhatIsSet(t *testing.T) {
	cases := map[string]struct {
		args map[string]interface{}
		want map[string]interface{}
	}{
		"severity only": {guardrailArgs("HIGH", ""), map[string]interface{}{"severity": "HIGH"}},
		"plan only":     {guardrailArgs("", testGuardrailPlanB), map[string]interface{}{"notificationPlanId": testGuardrailPlanB}},
		"neither":       {guardrailArgs("", ""), map[string]interface{}{}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := newFakeGuardrailPlanServer()
			d := guardrailPlanDriver(t, server)

			state, err := d.create(c.args)

			if err != nil {
				t.Fatal(err)
			}
			requireVariables(t, server.writes("CreateGuardrail")[0], with2(baseCreateVariables(), c.want))
			d.requireSettled(state, c.args)
		})
	}
}

// Any other value is refused at plan, and nothing is written.
func TestGuardrailSeverityOtherValuesAreRefusedAtPlan(t *testing.T) {
	for _, value := range []string{"critical", "High", "URGENT", "WARNING", "", " INFO"} {
		t.Run(value, func(t *testing.T) {
			server := newFakeGuardrailPlanServer()
			d := guardrailPlanDriver(t, server)

			_, errs := d.p.ValidateResource("turbot_guardrail", terraform.NewResourceConfigRaw(testGuardrailRaw(map[string]interface{}{"severity": value})))

			if len(errs) == 0 || !strings.Contains(errs[0].Error(), "CRITICAL, HIGH, MEDIUM, LOW, INFO") {
				t.Fatalf("expected the refusal naming the five levels, got %v", errs)
			}
			server.requireWrites(t)
		})
	}
}

// Changing each in place sends the new value, and only that one; the other is left out, so it is unchanged.
func TestGuardrailUpdateChangesEachInPlace(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("HIGH", testGuardrailPlanA))
	if err != nil {
		t.Fatal(err)
	}
	id := state.ID
	server.forget()

	args := guardrailArgs("LOW", testGuardrailPlanA)
	state = d.update(state, args)
	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": id, "severity": "LOW"})
	state = d.requireSettled(state, args)

	args = guardrailArgs("LOW", testGuardrailPlanB)
	state = d.update(state, args)
	requireVariables(t, server.writes("UpdateGuardrail")[1], map[string]interface{}{"id": id, "notificationPlanId": testGuardrailPlanB})
	d.requireSettled(state, args)

	server.requireWrites(t, "UpdateGuardrail", "UpdateGuardrail")
	if row := server.row(); row.Severity != "LOW" || row.PlanId != testGuardrailPlanB {
		t.Fatalf("the server holds %+v", row)
	}
}

// An update of something else leaves the two out, so it changes neither.
func TestGuardrailUpdateOfAnotherArgumentLeavesBothOut(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("HIGH", testGuardrailPlanA))
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	args := guardrailArgs("HIGH", testGuardrailPlanA)
	args["title"] = "renamed"
	state = d.update(state, args)

	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": state.ID, "title": "renamed"})
	if row := server.row(); row.Severity != "HIGH" || row.PlanId != testGuardrailPlanA {
		t.Fatalf("the server holds %+v", row)
	}
	d.requireSettled(state, args)
}

// Removing either argument is one update in place that sends null, and the guardrail then follows its type's severity, or
// the default guardrail plan, with no change in the next plan.
func TestGuardrailUpdateRemovingEachSendsNull(t *testing.T) {
	cases := map[string]struct {
		after map[string]interface{}
		want  map[string]interface{}
	}{
		"severity": {guardrailArgs("", testGuardrailPlanA), map[string]interface{}{"severity": nil}},
		"plan":     {guardrailArgs("CRITICAL", ""), map[string]interface{}{"notificationPlanId": nil}},
		"both":     {guardrailArgs("", ""), map[string]interface{}{"severity": nil, "notificationPlanId": nil}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := newFakeGuardrailPlanServer()
			d := guardrailPlanDriver(t, server)
			state, err := d.create(guardrailArgs("CRITICAL", testGuardrailPlanA))
			if err != nil {
				t.Fatal(err)
			}
			server.forget()

			state = d.update(state, c.after)

			server.requireWrites(t, "UpdateGuardrail")
			update := server.writes("UpdateGuardrail")[0]
			for key := range c.want {
				if value, sent := update[key]; !sent || value != nil {
					t.Fatalf("removing the argument must send %s as null, got %#v", key, update)
				}
			}
			requireVariables(t, update, with2(map[string]interface{}{"id": state.ID}, c.want))
			d.requireSettled(state, c.after)
			row := server.row()
			if _, removedSeverity := c.want["severity"]; removedSeverity && row.Severity != "" {
				t.Fatalf("the guardrail still has severity %q", row.Severity)
			}
			if _, removedPlan := c.want["notificationPlanId"]; removedPlan && row.PlanId != "" {
				t.Fatalf("the guardrail still has plan %q", row.PlanId)
			}
		})
	}
}

// Setting them on a guardrail that had neither, then taking them off again, is two updates and no replacement.
func TestGuardrailUpdateSetsThemOnAGuardrailThatHadNeither(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("", ""))
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	args := guardrailArgs("INFO", testGuardrailBuiltInAka)
	state = d.update(state, args)

	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": state.ID, "severity": "INFO", "notificationPlanId": testGuardrailBuiltInAka})
	d.requireSettled(state, args)
}

// A guardrail that sets neither and follows both defaults shows no change after a refresh or an import, and a
// read writes nothing.
func TestGuardrailFollowingBothDefaultsShowsNoChange(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	args := guardrailArgs("", "")
	state, err := d.create(args)
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	state = d.requireSettled(state, args)
	imported := d.importGuardrail(state.ID)

	if changed := plannedArguments(d.plan(imported, args)); len(changed) != 0 {
		t.Fatalf("after an import the plan changes %v", changed)
	}
	server.requireWrites(t)
	if state.Attributes["severity"] != "" || state.Attributes["notification_plan_id"] != "" {
		t.Fatalf("state holds %q and %q", state.Attributes["severity"], state.Attributes["notification_plan_id"])
	}
}

// importGuardrail runs an import the way Terraform does: the provider's importer, then a refresh.
func (d *lifecycleDriver) importGuardrail(id string) *terraform.InstanceState {
	d.t.Helper()
	states, err := d.p.ImportState(d.info, id)
	if err != nil {
		d.t.Fatalf("importing: %s", err)
	}
	if len(states) != 1 {
		d.t.Fatalf("an import gave %d states", len(states))
	}
	refreshed, err := d.refresh(states[0])
	if err != nil {
		d.t.Fatalf("refreshing the import: %s", err)
	}
	return refreshed
}

// An import brings back the severity and the plan, and a configuration that names the same plan by its id plans no change.
func TestGuardrailImportBringsBackSeverityAndPlan(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("MEDIUM", testGuardrailPlanB))
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	imported := d.importGuardrail(state.ID)

	if imported.Attributes["severity"] != "MEDIUM" || imported.Attributes["notification_plan_id"] != testGuardrailPlanB {
		t.Fatalf("an import holds severity %q and plan %q", imported.Attributes["severity"], imported.Attributes["notification_plan_id"])
	}
	if changed := plannedArguments(d.plan(imported, guardrailArgs("MEDIUM", testGuardrailPlanB))); len(changed) != 0 {
		t.Fatalf("the plan after an import changes %v", changed)
	}
	server.requireWrites(t)
}

// Destroy is the guardrail's own delete, with the guardrail's id.
func TestGuardrailDeleteWithSeverityAndPlanUsesItsOwnMutation(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("LOW", testGuardrailPlanA))
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	next, err := d.destroy(state)

	if err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t, "DeleteGuardrail")
	requireVariables(t, server.writes("DeleteGuardrail")[0], map[string]interface{}{"id": state.ID})
	if next != nil && next.ID != "" {
		t.Fatalf("the guardrail is still in state: %v", next)
	}
	if server.row() != nil {
		t.Fatal("the guardrail is still on the server")
	}
}

// A change made in the console shows as a change in the next plan, and applying it puts the configuration back.
func TestGuardrailDriftInSeverityAndPlanIsPlannedBack(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	args := guardrailArgs("HIGH", testGuardrailPlanA)
	state, err := d.create(args)
	if err != nil {
		t.Fatal(err)
	}
	server.set(func(row *fakeGuardrailRow) { row.Severity, row.PlanId = "INFO", testGuardrailPlanB })

	refreshed, err := d.refresh(state)
	if err != nil {
		t.Fatal(err)
	}

	if got := plannedArguments(d.plan(refreshed, args)); !reflect.DeepEqual(got, []string{"notification_plan_id", "severity"}) {
		t.Fatalf("the plan changes %v", got)
	}
	server.forget()
	state = d.update(refreshed, args)
	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": state.ID, "severity": "HIGH", "notificationPlanId": testGuardrailPlanA})
	d.requireSettled(state, args)
}

// A plan the guardrail was given outside Terraform, with the configuration naming none, plans the removal.
func TestGuardrailPlanChosenOutsideTerraformIsPlannedForRemoval(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	args := guardrailArgs("", "")
	state, err := d.create(args)
	if err != nil {
		t.Fatal(err)
	}
	server.set(func(row *fakeGuardrailRow) { row.Severity, row.PlanId = "CRITICAL", testGuardrailPlanA })
	refreshed, err := d.refresh(state)
	if err != nil {
		t.Fatal(err)
	}
	server.forget()

	state = d.update(refreshed, args)

	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": state.ID, "severity": nil, "notificationPlanId": nil})
	d.requireSettled(state, args)
}

// The server refuses a plan that is not a guardrail plan, in its own words, and nothing is made.
func TestGuardrailPlanThatIsNotAGuardrailPlanIsRefusedByTheServer(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)

	_, err := d.create(guardrailArgs("", testGuardrailWorkspacePln))

	if err == nil || !strings.Contains(err.Error(), "is not a guardrail plan") {
		t.Fatalf("expected the server's refusal, got %v", err)
	}
	if server.row() != nil {
		t.Fatal("a guardrail was made")
	}
}

// Guardrails 5.61 has neither field. A configuration that sets neither plans, applies, refreshes and imports as it does
// today: nothing it sends or selects names either.
func TestGuardrailOnAnOlderServerWithNeitherArgumentWorksAsBefore(t *testing.T) {
	server := newFakeGuardrailPlanServer().olderServer()
	d := guardrailPlanDriver(t, server)
	args := guardrailArgs("", "")

	state, err := d.create(args)
	if err != nil {
		t.Fatal(err)
	}
	state = d.requireSettled(state, args)
	imported := d.importGuardrail(state.ID)
	args["title"] = "renamed"
	state = d.update(imported, args)
	d.requireSettled(state, args)
	_, err = d.destroy(state)

	if err != nil {
		t.Fatal(err)
	}
	server.requireWrites(t, "CreateGuardrail", "UpdateGuardrail", "DeleteGuardrail")
	for _, write := range append(server.writes("CreateGuardrail"), server.writes("UpdateGuardrail")...) {
		for _, key := range []string{"severity", "notificationPlanId"} {
			if _, ok := write[key]; ok {
				t.Fatalf("a write names %s on a server that has none: %#v", key, write)
			}
		}
	}
	for _, document := range server.readDocuments() {
		if strings.Contains(document, "severity") {
			t.Fatalf("a read selects severity on a server that has none:\n%s", document)
		}
	}
	if got := server.count("FeatureFlag"); got != 0 {
		t.Fatalf("the preview is asked about %d times with no plan set", got)
	}
}

// On Guardrails 5.61, either argument is refused at plan with a message that names the release, and again at apply.
func TestGuardrailOnAnOlderServerRefusesEachArgument(t *testing.T) {
	cases := map[string]struct {
		args     map[string]interface{}
		argument string
	}{
		"severity": {guardrailArgs("HIGH", ""), "severity"},
		"plan":     {guardrailArgs("", testGuardrailPlanA), "notification_plan_id"},
		"both":     {guardrailArgs("HIGH", testGuardrailPlanA), "severity"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			server := newFakeGuardrailPlanServer().olderServer()
			d := guardrailPlanDriver(t, server)

			_, planErr := d.p.Diff(d.info, nil, terraform.NewResourceConfigRaw(c.args))

			if planErr == nil || !strings.Contains(planErr.Error(), c.argument+" needs Guardrails 5.63 or later") || !strings.Contains(planErr.Error(), "5.61.0") {
				t.Fatalf("expected the plan to name the release it needs and the one it runs, got %v", planErr)
			}

			// Apply checks again, for a plan made without a client or before the server changed.
			resourceData := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, c.args)
			applyErr := resourceTurbotGuardrailCreate(resourceData, d.p.Meta())
			if applyErr == nil || !strings.Contains(applyErr.Error(), "needs Guardrails 5.63 or later") {
				t.Fatalf("expected the apply to refuse, got %v", applyErr)
			}
			server.requireWrites(t)
		})
	}
}

// An update that sets one on a server without it is refused at apply, before any write.
func TestGuardrailUpdateRefusesEachArgumentOnAnOlderServer(t *testing.T) {
	server := newFakeGuardrailPlanServer().olderServer()
	d := guardrailPlanDriver(t, server)
	resourceData := testGuardrailUpdateData(t, testGuardrailRaw(nil), guardrailArgs("LOW", ""))

	err := resourceTurbotGuardrailUpdate(resourceData, d.p.Meta())

	if err == nil || !strings.Contains(err.Error(), "severity needs Guardrails 5.63 or later") {
		t.Fatalf("expected the refusal, got %v", err)
	}
	server.requireWrites(t)
}

// With the Notifications preview off, notification_plan_id is refused at plan and severity still works.
func TestGuardrailWithThePreviewOffRefusesThePlanAndKeepsSeverity(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	server.previewOn = false
	d := guardrailPlanDriver(t, server)

	_, planErr := d.p.Diff(d.info, nil, terraform.NewResourceConfigRaw(guardrailArgs("", testGuardrailPlanA)))

	if planErr == nil || !strings.Contains(planErr.Error(), apiClient.NotificationsPreviewOffMessage) || !strings.Contains(planErr.Error(), "notification_plan_id") {
		t.Fatalf("expected the plan to say the preview is off, got %v", planErr)
	}
	server.requireWrites(t)

	args := guardrailArgs("HIGH", "")
	state, err := d.create(args)
	if err != nil {
		t.Fatalf("severity needs no preview: %s", err)
	}
	requireVariables(t, server.writes("CreateGuardrail")[0], with2(baseCreateVariables(), map[string]interface{}{"severity": "HIGH"}))
	d.requireSettled(state, args)
}

// A preview that went off after the plan is refused by the server in its own words, and said in the provider's.
func TestGuardrailServersOwnRefusalForThePreviewIsRewritten(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	if _, err := d.p.Diff(d.info, nil, terraform.NewResourceConfigRaw(guardrailArgs("", testGuardrailPlanA))); err != nil {
		t.Fatal(err)
	}
	// The apply's own check asks the server too, so only the server's refusal is reached by asking the client directly.
	client := d.p.Meta().(*apiClient.Client)
	server.previewOn = false

	_, err := client.CreateGuardrail(map[string]interface{}{"type": testGuardrailEncryptionType, "title": "x", "mode": map[string]interface{}{"value": "Check"}, "notificationPlanId": testGuardrailPlanA})

	if err == nil || err.Error() != apiClient.NotificationsPreviewOffMessage {
		t.Fatalf("got %v", err)
	}
}

// A plan with neither argument set asks nothing of the server about either, so it plans as before. With one set, the
// server is asked once per run however many plans are made.
func TestGuardrailPlansAskAboutSeverityAndPlanOnlyWhenSet(t *testing.T) {
	server := newFakeGuardrailPlanServer().olderServer()
	d := guardrailPlanDriver(t, server)
	for i := 0; i < 3; i++ {
		if _, err := d.p.Diff(d.info, nil, terraform.NewResourceConfigRaw(guardrailArgs("", ""))); err != nil {
			t.Fatal(err)
		}
	}
	if got := server.count("InputFields"); got != 0 {
		t.Fatalf("a plan with neither argument asked %d times", got)
	}

	newer := newFakeGuardrailPlanServer()
	d = guardrailPlanDriver(t, newer)
	for i := 0; i < 3; i++ {
		if _, err := d.p.Diff(d.info, nil, terraform.NewResourceConfigRaw(guardrailArgs("HIGH", testGuardrailPlanA))); err != nil {
			t.Fatal(err)
		}
	}
	if got := newer.count("InputFields"); got != 2 {
		t.Fatalf("expected one question for each of the create and the update input, got %d", got)
	}
	if got := newer.count("FeatureFlag"); got != 1 {
		t.Fatalf("expected the preview to be asked once, got %d", got)
	}
}

// A server that cannot be asked whether it has severity is read as one without, as a read was before: a refresh does not fail
// for want of an answer to a question it never needed to ask.
func TestGuardrailReadSurvivesAServerThatCannotBeAskedAboutSeverity(t *testing.T) {
	server := newFakeGuardrailPlanServer().olderServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("", ""))
	if err != nil {
		t.Fatal(err)
	}
	// A client of a server whose introspection fails.
	failing := newFakeGuardrails(t).answerBy(func(call fakeCall) (string, bool) {
		if strings.Contains(call.Query, "__type") {
			return graphqlError("introspection is disabled"), true
		}
		return data(map[string]interface{}{"guardrail": server.readRow(server.row(), false)}), true
	}).client()
	resourceData := schema.TestResourceDataRaw(t, resourceTurbotGuardrail().Schema, testGuardrailRaw(nil))
	resourceData.SetId(state.ID)

	if err := resourceTurbotGuardrailRead(resourceData, failing); err != nil {
		t.Fatalf("the refresh failed: %s", err)
	}
	if resourceData.Get("title") != "tf-acc-unit" {
		t.Fatalf("the read did not set state: %v", resourceData.State())
	}
}

// What a plan names by another form than the server holds is kept as written, only when it is the same plan.
func TestGuardrailKeepsThePlanAsWrittenOnlyWhenItIsTheSamePlan(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	args := guardrailArgs("", "plan-a-aka")
	state, err := d.create(args)
	if err != nil {
		t.Fatal(err)
	}
	if got := server.row().PlanId; got != testGuardrailPlanA {
		t.Fatalf("the server holds %q, want the plan's id", got)
	}
	state = d.requireSettled(state, args)
	if state.Attributes["notification_plan_id"] != "plan-a-aka" {
		t.Fatalf("state holds %q, want the aka as written", state.Attributes["notification_plan_id"])
	}

	// Another plan chosen outside Terraform is not the plan the state holds.
	server.set(func(row *fakeGuardrailRow) { row.PlanId = testGuardrailPlanB })
	refreshed, err := d.refresh(state)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Attributes["notification_plan_id"] != testGuardrailPlanB {
		t.Fatalf("state holds %q, want the plan the server holds", refreshed.Attributes["notification_plan_id"])
	}
	if got := plannedArguments(d.plan(refreshed, args)); !reflect.DeepEqual(got, []string{"notification_plan_id"}) {
		t.Fatalf("the plan changes %v", got)
	}
}

// An import holds the plan's id, so a configuration that names the plan by its aka shows one update in place after an
// import, which sends the aka, and none after that. The docs say so.
func TestGuardrailImportThenAkaConfigShowsOneUpdateThenSettles(t *testing.T) {
	server := newFakeGuardrailPlanServer()
	d := guardrailPlanDriver(t, server)
	state, err := d.create(guardrailArgs("", testGuardrailPlanA))
	if err != nil {
		t.Fatal(err)
	}
	imported := d.importGuardrail(state.ID)
	args := guardrailArgs("", testGuardrailBuiltInAka)
	server.set(func(row *fakeGuardrailRow) { row.PlanId = "builtin-guardrail" })
	imported, err = d.refresh(imported)
	if err != nil {
		t.Fatal(err)
	}

	if got := plannedArguments(d.plan(imported, args)); !reflect.DeepEqual(got, []string{"notification_plan_id"}) {
		t.Fatalf("expected the one update, got %v", got)
	}
	server.forget()
	state = d.update(imported, args)

	requireVariables(t, server.writes("UpdateGuardrail")[0], map[string]interface{}{"id": state.ID, "notificationPlanId": testGuardrailBuiltInAka})
	d.requireSettled(state, args)
}
