package turbot

import (
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// The user search attributes of an LDAP directory are a list in Guardrails. These tests cover what the table in
// identity_lifecycle_cases_test.go cannot say: a list taken away, a list reordered, and a directory that never had one.

func ldapCase(t *testing.T) lifecycleCase {
	t.Helper()
	for _, c := range lifecycleCases() {
		if c.resource == "turbot_ldap_directory" {
			return c
		}
	}
	t.Fatal("no lifecycle case for turbot_ldap_directory")
	return lifecycleCase{}
}

// without is the arguments with one taken out.
func without(args map[string]interface{}, arg string) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range args {
		if k != arg {
			out[k] = v
		}
	}
	return out
}

// apply plans the new configuration against the state, applies it and reads the object again, as the next plan would.
func (d *lifecycleDriver) apply(state *terraform.InstanceState, args map[string]interface{}) *terraform.InstanceState {
	d.t.Helper()
	diff := d.plan(state, args)
	if diff.Empty() {
		d.t.Fatalf("the configuration plans no change")
	}
	applied, err := d.p.Apply(d.info, state, diff)
	if err != nil {
		d.t.Fatalf("apply: %s", err)
	}
	refreshed, err := d.refresh(applied)
	if err != nil || refreshed == nil {
		d.t.Fatalf("read: %v, %v", refreshed, err)
	}
	return refreshed
}

// Taking the argument out of the configuration clears the list in Guardrails, and the next plan shows no change.
func TestLdapDirectoryRemovingUserSearchAttributesClearsThem(t *testing.T) {
	c := ldapCase(t)
	f, d, state := c.created(t)
	config := without(c.config, "user_search_attributes")

	state = d.apply(state, config)

	requireOps(t, f, "updateLdapDirectory")
	sent, ok := f.input("updateLdapDirectory")["userSearchAttributes"].([]interface{})
	if !ok || len(sent) != 0 {
		t.Errorf("the update sent userSearchAttributes = %v (a list: %v), want an empty list", f.input("updateLdapDirectory")["userSearchAttributes"], ok)
	}
	if kept := f.object(state.ID)["userSearchAttributes"]; !jsonEqual(kept, []interface{}{}) {
		t.Errorf("Guardrails holds %s, want an empty list", prettyJSON(kept))
	}
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("the plan after the list was cleared must show no change, got %v", changedAttributes(diff))
	}
}

// An empty list in the configuration clears it the same way.
func TestLdapDirectoryEmptyUserSearchAttributesClearsThem(t *testing.T) {
	c := ldapCase(t)
	f, d, state := c.created(t)
	config := with(c.config, lifecycleChange{arg: "user_search_attributes", value: []interface{}{}})

	state = d.apply(state, config)

	if kept := f.object(state.ID)["userSearchAttributes"]; !jsonEqual(kept, []interface{}{}) {
		t.Errorf("Guardrails holds %s, want an empty list", prettyJSON(kept))
	}
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("the plan after the list was cleared must show no change, got %v", changedAttributes(diff))
	}
}

// Changing only the order of the list is a change: it reaches Guardrails in the new order, and the next plan settles.
func TestLdapDirectoryReorderedUserSearchAttributesReachGuardrails(t *testing.T) {
	c := ldapCase(t)
	f, d, state := c.created(t)
	config := with(c.config, lifecycleChange{arg: "user_search_attributes", value: []interface{}{"mail", "cn"}})

	state = d.apply(state, config)

	requireOps(t, f, "updateLdapDirectory")
	if got := f.input("updateLdapDirectory")["userSearchAttributes"]; !jsonEqual(got, []interface{}{"mail", "cn"}) {
		t.Errorf("the update sent %s, want [mail, cn]", prettyJSON(got))
	}
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("the plan after the reorder must show no change, got %v", changedAttributes(diff))
	}
}

// A directory that never had the argument sends none on create or on update, and its plan stays empty after a read.
func TestLdapDirectoryWithoutUserSearchAttributesSendsNone(t *testing.T) {
	c := ldapCase(t)
	config := without(c.config, "user_search_attributes")
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if _, sent := f.input("createLdapDirectory")["userSearchAttributes"]; sent {
		t.Errorf("the create sent userSearchAttributes for a directory without them")
	}
	if state, err = d.refresh(state); err != nil || state == nil {
		t.Fatalf("read: %v, %v", state, err)
	}
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("the plan after a read must show no change, got %v", changedAttributes(diff))
	}
	f.forget()

	state = d.apply(state, with(config, lifecycleChange{arg: "title", value: "ldap 2"}))

	requireOps(t, f, "updateLdapDirectory")
	if _, sent := f.input("updateLdapDirectory")["userSearchAttributes"]; sent {
		t.Errorf("an update of the title sent userSearchAttributes for a directory without them")
	}
}
