package turbot

import (
	"strings"
	"testing"
)

// A create that works must leave the new object in state, whatever happens to the calls that follow it. The provider reads
// the new object's parent for its akas after a create: when that read fails, the object is in Guardrails and must be in
// state too, or the next apply makes a second one. The read is not a reason to fail the create, since an error makes
// Terraform taint the object and replace it.
//
// The test covers every resource of the lifecycle table and both attachments, so a resource added later with the fault
// fails here. A resource whose create reads nothing after the write passes as it is.
func TestCreateKeepsTheObjectWhenTheReadAfterItFails(t *testing.T) {
	cases := map[string]lifecycleCase{}
	for _, c := range lifecycleCases() {
		cases[c.resource] = c
	}
	for _, a := range attachmentCases {
		cases[a.resource] = a.lifecycle()
	}
	// outOfScope are the resources this test leaves out, each with its reason. Never add a name without one.
	outOfScope := map[string]string{
		"turbot_mod": "its install waits for the mod to build and, when that fails, tells the person how to import it (#315)",
	}
	for name, c := range cases {
		name, c := name, c
		t.Run(name, func(t *testing.T) {
			if reason, ok := outOfScope[name]; ok {
				t.Skip(reason)
			}
			f := c.server(t)
			d := c.driver(t, f)
			before := f.ids()
			// storeAkas reads the parent with the resource query.
			f.failOn("resource", "Service Unavailable: try again")

			state, err := d.create(c.config)

			if err != nil {
				t.Fatalf("the create worked and only the read after it failed: the create must succeed, got %s", err)
			}
			if state == nil || state.ID == "" {
				t.Fatalf("the object is in Guardrails (writes %v) and not in state", f.ops())
			}
			// An attachment and a mute make no object of their own: the write is all there is to see.
			if c.create != "" && c.existing == "" && lifecycleID(f, before) == "" {
				t.Fatalf("the create made nothing on the server; the writes were %v", f.ops())
			}
			writes := len(f.ops())

			// The server answers again: the next refresh fills in what the read would have, and the next plan has no
			// create and no replacement to make.
			f.healOp("resource")
			refreshed, err := d.refresh(state)
			if err != nil || refreshed == nil {
				t.Fatalf("the refresh after the server recovered: %v, %v", refreshed, err)
			}
			if diff := d.plan(refreshed, c.config); !diff.Empty() {
				t.Errorf("the plan after the refresh must show no change, got %v (requires new: %v)", changedAttributes(diff), diff.RequiresNew())
			}
			if got := len(f.ops()); got != writes {
				t.Errorf("a refresh and a plan wrote %v after the create", f.ops()[writes:])
			}
		})
	}
}

// A create the server refuses leaves nothing in state, with the read after it failing too.
func TestCreateRefusedByTheServerLeavesNothingInStateWhenReadsFailToo(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			f := c.server(t)
			d := c.driver(t, f)
			f.failOn(c.create, "Forbidden: Insufficient permissions for resource 100")
			f.failOn("resource", "Service Unavailable: try again")

			state, err := d.create(c.config)

			if err == nil {
				t.Fatalf("the server refused the create and the person saw no error")
			}
			if state != nil && state.ID != "" {
				t.Errorf("a refused create left id %q in state", state.ID)
			}
		})
	}
}

func policySettingCase(t *testing.T) lifecycleCase {
	t.Helper()
	for _, c := range lifecycleCases() {
		if c.resource == "turbot_policy_setting" {
			return c
		}
	}
	t.Fatal("no lifecycle case for turbot_policy_setting")
	return lifecycleCase{}
}

// A policy setting whose update the server refuses stays in state, with what it held before, so the next plan still wants
// the change, and a corrected value applies. A value the policy type does not allow is refused as a data validation
// error, which the provider retries as a valueSource, and both answers are refusals.
func TestPolicySettingFailedUpdateStaysInState(t *testing.T) {
	for name, refusal := range map[string]string{
		"refused":              "Forbidden: Insufficient permissions for resource 100",
		"not an allowed value": "Data validation failed: value huge is not one of small, medium",
	} {
		refusal := refusal
		t.Run(name, func(t *testing.T) {
			c := policySettingCase(t)
			f, d, state := c.created(t)
			f.failOn("updatePolicySetting", refusal)
			bad := with(c.config, lifecycleChange{arg: "value", value: "huge"})

			after, err := d.p.Apply(d.info, state, d.plan(state, bad))

			if err == nil || !strings.Contains(err.Error(), refusal) {
				t.Fatalf("the person must see the server's error %q, got %v", refusal, err)
			}
			if after == nil || after.ID != state.ID {
				t.Fatalf("the failed update dropped the setting from state: %v", after)
			}
			if got := after.Attributes["value"]; got != "small" {
				t.Errorf("state holds value %q after the refused update, want what it held before: small", got)
			}
			if diff := d.plan(after, bad); diff.Empty() {
				t.Errorf("the plan of the refused value must still show a change")
			}
			if !f.has(state.ID) {
				t.Errorf("the failed update lost the object")
			}

			// A corrected value applies, as an update of the same setting.
			f.healOp("updatePolicySetting")
			f.forget()
			good := with(c.config, lifecycleChange{arg: "value", value: "medium"})
			fixed, err := d.p.Apply(d.info, after, d.plan(after, good))
			if err != nil {
				t.Fatalf("applying a corrected value: %s", err)
			}
			requireOps(t, f, "updatePolicySetting")
			if fixed == nil || fixed.ID != state.ID || fixed.Attributes["value"] != "medium" {
				t.Errorf("after the corrected update the state is %v, want id %s and value medium", fixed, state.ID)
			}
		})
	}
}
