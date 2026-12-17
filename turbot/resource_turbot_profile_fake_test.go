package turbot

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// What a profile does on Guardrails 5.61 (#263), against the shared fake server (fake_guardrails_test.go): no workspace
// and no credentials. The fake refuses the generic createResource and updateResource for a profile with the words
// Guardrails uses, makes every new profile Active, and stores no external id, so the provider has to use createProfile,
// updateProfile and deleteProfile and to keep the external id itself. The whole life of the resource is in the lifecycle
// table (identity_lifecycle_cases_test.go); this file holds what the table cannot say.

func profileCase(t *testing.T) lifecycleCase {
	t.Helper()
	return lifecycleCaseOf(t, "turbot_profile")
}

// The fake is a faithful stand-in only if it refuses what 5.61 refuses: without this, every other test of a profile would
// pass on a provider that still sends the generic mutations.
func TestFakeRefusesTheGenericWriteOfAProfile(t *testing.T) {
	c := profileCase(t)
	f, d, state := c.created(t)
	client := f.client()

	_, err := client.CreateResource(map[string]interface{}{
		"parent": lifecycleParentAka, "type": fakeProfileType, "data": map[string]interface{}{"title": "Bob"},
	})
	if err == nil || !strings.Contains(err.Error(), "Use createProfile to create a profile: the generic resource mutations cannot create an identity resource") {
		t.Errorf("createResource of a profile: %v", err)
	}
	_, err = client.UpdateResource(map[string]interface{}{"id": state.ID, "data": map[string]interface{}{"title": "Bob"}})
	if err == nil || !strings.Contains(err.Error(), "Use updateProfile to update a profile: the generic resource mutations cannot update an identity resource") {
		t.Errorf("updateResource of a profile: %v", err)
	}
	// What the fake refuses, it does not store.
	if got := f.object(state.ID)["title"]; got != "Alice" {
		t.Errorf("the refused update changed the title to %v", got)
	}
	// The generic delete is taken for a profile.
	if err := client.DeleteResource(state.ID); err != nil {
		t.Errorf("deleteResource of a profile: %s", err)
	}
	_ = d
}

// A new profile with status Inactive is made Active by createProfile and then made inactive by an updateProfile in the same
// apply. The status goes both ways, each change is one updateProfile, and the next plan after each shows no change.
func TestProfileStatusInactiveOnCreateAndBothWays(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)
	inactive := with(c.config, lifecycleChange{arg: "status", value: "Inactive"})

	state, err := d.create(inactive)

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireOps(t, f, "createProfile", "updateProfile")
	if got := f.callsTo("createProfile")[0].Variables["input"].(map[string]interface{})["status"]; got != "INACTIVE" {
		t.Errorf("createProfile sent status %v, want INACTIVE", got)
	}
	requireInput(t, f, "updateProfile", map[string]interface{}{"id": state.ID, "status": "INACTIVE"})
	if got := f.object(state.ID)["status"]; got != "Inactive" {
		t.Errorf("Guardrails holds status %v, want Inactive", got)
	}
	if got := state.Attributes["status"]; got != "Inactive" {
		t.Errorf("the state holds status %q, want Inactive", got)
	}
	state = d.requireSettled(state, inactive)

	f.forget()
	active := with(c.config, lifecycleChange{arg: "status", value: "Active"})
	state = d.update(state, active)
	requireOps(t, f, "updateProfile")
	if got := f.input("updateProfile")["status"]; got != "ACTIVE" {
		t.Errorf("making it Active sent status %v, want ACTIVE", got)
	}
	if got := f.object(state.ID)["status"]; got != "Active" {
		t.Errorf("Guardrails holds status %v after the change to Active", got)
	}
	state = d.requireSettled(state, active)

	f.forget()
	state = d.update(state, inactive)
	requireOps(t, f, "updateProfile")
	if got := f.object(state.ID)["status"]; got != "Inactive" {
		t.Errorf("Guardrails holds status %v after the change to Inactive", got)
	}
	d.requireSettled(state, inactive)
}

// A new Active profile is one createProfile: no update follows.
func TestProfileActiveOnCreateSendsNoUpdate(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)

	state, err := d.create(c.config)

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requireOps(t, f, "createProfile")
	d.requireSettled(state, c.config)
}

// When the status update fails the profile is in Guardrails, so the person is told which profile it is and that it is
// still Active, with the server's words. The create fails, as the apply did not finish what it was asked.
func TestProfileInactiveOnCreateFailingToUpdateSaysWhatHappened(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)
	f.failOn("updateProfile", "Forbidden: Insufficient permissions for resource 100")

	state, err := d.create(with(c.config, lifecycleChange{arg: "status", value: "Inactive"}))

	if err == nil {
		t.Fatalf("the profile is Active in Guardrails and the apply reported success")
	}
	for _, want := range []string{"was created, but making it Inactive failed", "Forbidden: Insufficient permissions for resource 100"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error %q lacks %q", err, want)
		}
	}
	if state == nil || state.ID == "" {
		t.Fatalf("the profile exists in Guardrails and is not in state")
	}
	if got := state.Attributes["status"]; got != "Active" {
		t.Errorf("the state holds status %q, want what Guardrails holds, Active", got)
	}
}

// A profile id the directory already holds is updated and made Active by createProfile, so the new resource is that profile.
func TestProfileCreateForAProfileIdTheDirectoryHoldsTakesThatProfile(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)
	first, err := d.create(c.config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.set(first.ID, "status", "Inactive")
	before := f.ids()
	f.forget()
	again := with(c.config, lifecycleChange{arg: "title", value: "Alice Again"})

	state, err := d.create(again)

	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if state.ID != first.ID {
		t.Errorf("the second profile has id %s, want the existing %s", state.ID, first.ID)
	}
	if got := len(f.ids()); got != len(before) {
		t.Errorf("Guardrails holds %d objects, was %d: the profile was made twice", got, len(before))
	}
	requireOps(t, f, "createProfile")
	if got := f.object(state.ID); got["status"] != "Active" || got["title"] != "Alice Again" {
		t.Errorf("the profile holds status %v and title %v, want Active and Alice Again", got["status"], got["title"])
	}
	d.requireSettled(state, again)
}

// Guardrails stores no external id. The value Terraform holds stays through a refresh, so the plan after a create and
// after a refresh shows no change.
func TestProfileExternalIdStaysInStateThroughRefreshes(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)

	state, err := d.create(c.config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	if got := state.Attributes["external_id"]; got != "ext-1" {
		t.Errorf("after the create, external_id is %q, want the configured ext-1", got)
	}
	if _, stored := f.object(state.ID)["externalId"]; stored {
		t.Errorf("the fake stores an externalId field, and Guardrails does not")
	}
	for round := 1; round <= 2; round++ {
		state = d.requireSettled(state, c.config)
		if got := state.Attributes["external_id"]; got != "ext-1" {
			t.Errorf("after refresh %d, external_id is %q, want ext-1", round, got)
		}
	}
}

// After an import Terraform holds no external id. A configuration that sets one plans that change and nothing else; the
// apply sends nothing, puts the configured value into state, and the next plan shows no change. A configuration that
// leaves it out plans no change.
func TestProfileExternalIdOfAnImportedProfileGoesIntoStateAndSendsNothing(t *testing.T) {
	c := profileCase(t)
	f, d, created := c.created(t)
	imported, err := d.p.ImportState(d.info, created.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state := d.refreshed(imported[0])
	if got := state.Attributes["external_id"]; got != "" {
		t.Fatalf("after an import, external_id is %q: Guardrails returns none", got)
	}
	requirePlanned(t, d, state, without(c.config, "external_id"))
	requirePlanned(t, d, state, c.config, "external_id")

	f.forget()
	state = d.update(state, c.config)

	requireOps(t, f)
	if got := state.Attributes["external_id"]; got != "ext-1" {
		t.Errorf("after the apply, external_id is %q, want the configured ext-1", got)
	}
	d.requireSettled(state, c.config)
	requireOps(t, f)
}

// Once Terraform holds an external id, changing it is refused at plan time, and so is removing it. Nothing is sent.
func TestProfileExternalIdCannotBeChangedOrRemovedOnceHeld(t *testing.T) {
	c := profileCase(t)
	f, d, state := c.created(t)

	for name, args := range map[string]map[string]interface{}{
		"changed": with(c.config, lifecycleChange{arg: "external_id", value: "ext-2"}),
		"removed": without(c.config, "external_id"),
	} {
		err := d.planError(state, args)
		if err == nil {
			t.Errorf("%s: the plan must be refused", name)
			continue
		}
		for _, want := range []string{"external_id cannot be changed", `"ext-1"`, "replacing it deletes it"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal %q lacks %q", name, err, want)
			}
		}
	}
	requireOps(t, f)
}

// The arguments only Guardrails sets are optional and computed: left out they plan no change, and they take what Guardrails
// holds. Set to a value it does not hold, on a new profile or an existing one, they are refused at plan time by name;
// set to the value it holds, they plan no change.
func TestProfileArgumentsOnlyGuardrailsSets(t *testing.T) {
	c := profileCase(t)
	args := map[string]interface{}{
		"middle_name": "Q", "directory_pool_id": "pool-1", "last_login_timestamp": "2024-01-01T00:00:00Z",
	}
	for arg, value := range args {
		arg, value := arg, value
		t.Run(arg, func(t *testing.T) {
			f, d, state := c.created(t)

			// A new profile cannot be given it.
			err := d.planError(nil, with(c.config, lifecycleChange{arg: arg, value: value}))
			if err == nil || !strings.Contains(err.Error(), arg+" cannot be set on a new profile") {
				t.Errorf("a new profile with %s must be refused by name, got %v", arg, err)
			}

			// An existing one is not changed to a value Guardrails does not hold.
			err = d.planError(state, with(c.config, lifecycleChange{arg: arg, value: value}))
			if err == nil {
				t.Fatalf("changing %s to a value Guardrails does not hold must be refused", arg)
			}
			for _, want := range []string{arg + " cannot be changed on an existing profile", `"` + value.(string) + `"`} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal %q lacks %q", err, want)
				}
			}

			// Guardrails holds it, as it does for a profile that has signed in: left out of the configuration, the plan
			// shows no change, and set to the same value, none either.
			f.set(state.ID, strings.Join(camelParts(arg), ""), value)
			state = d.refreshed(state)
			if got := state.Attributes[arg]; got != value {
				t.Errorf("after the read, %s is %q, want what Guardrails holds, %q", arg, got, value)
			}
			requirePlanned(t, d, state, c.config)
			requirePlanned(t, d, state, with(c.config, lifecycleChange{arg: arg, value: value}))
			requireOps(t, f)
		})
	}
}

// camelParts is a snake case name as the words of its camel case name.
func camelParts(name string) []string {
	var parts []string
	for i, part := range strings.Split(name, "_") {
		if i > 0 && part != "" {
			part = strings.ToUpper(part[:1]) + part[1:]
		}
		parts = append(parts, part)
	}
	return parts
}

// An existing profile that has them in Guardrails is not changed by a configuration that leaves them out, even after an
// import, and the update of something else keeps them.
func TestProfileKeepsWhatGuardrailsSetsThroughAnUpdate(t *testing.T) {
	c := profileCase(t)
	f, d, state := c.created(t)
	f.set(state.ID, "middleName", "Quincy")
	state = d.refreshed(state)
	changed := with(c.config, lifecycleChange{arg: "title", value: "Alice 2"})

	state = d.update(state, changed)

	if got := state.Attributes["middle_name"]; got != "Quincy" {
		t.Errorf("after an update, middle_name is %q, want Quincy", got)
	}
	if _, sent := f.input("updateProfile")["middleName"]; sent {
		t.Errorf("the update sent middleName, which no mutation takes: %v", f.input("updateProfile"))
	}
	d.requireSettled(state, changed)
}

// A status Guardrails does not have is refused when the configuration is validated, before any plan.
func TestProfileStatusMustBeActiveOrInactive(t *testing.T) {
	c := profileCase(t)
	f := c.server(t)
	d := c.driver(t, f)

	for _, status := range []string{"Disabled", "active", "ACTIVE", ""} {
		config := terraform.NewResourceConfigRaw(with(c.config, lifecycleChange{arg: "status", value: status}))
		_, errs := d.p.ValidateResource(c.resource, config)
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "status must be") {
			t.Errorf("status %q must be refused when validated, got %v", status, errs)
		}
	}
	for _, status := range []string{"Active", "Inactive"} {
		config := terraform.NewResourceConfigRaw(with(c.config, lifecycleChange{arg: "status", value: status}))
		if _, errs := d.p.ValidateResource(c.resource, config); len(errs) != 0 {
			t.Errorf("status %q is valid, got %v", status, errs)
		}
	}
	requireOps(t, f)
}

// No plan replaces a profile: replacing deletes it and the grants it holds.
func TestProfileNoChangeOfConfigurationReplacesIt(t *testing.T) {
	c := profileCase(t)
	_, d, state := c.created(t)

	for arg, value := range map[string]interface{}{
		"parent": "tmod:@turbot/turbot#/other", "profile_id": "other@example.com", "external_id": "ext-2", "title": "Alice 2",
		"status": "Inactive", "email": "other@example.com", "picture": "https://example.com/other.png",
	} {
		diff, err := d.p.Diff(d.info, state, terraform.NewResourceConfigRaw(with(c.config, lifecycleChange{arg: arg, value: value})))
		if err != nil {
			continue // refused at plan time: nothing is planned at all
		}
		if diff != nil && diff.RequiresNew() {
			t.Errorf("changing %s plans a replacement", arg)
		}
	}
}

// No write of a profile or a directory is the generic one, through a whole life of create, update and destroy.
func TestIdentityResourcesNeverSendAGenericMutation(t *testing.T) {
	for _, name := range []string{
		"turbot_profile", "turbot_local_directory", "turbot_google_directory", "turbot_ldap_directory", "turbot_saml_directory",
		"turbot_turbot_directory",
	} {
		name := name
		t.Run(name, func(t *testing.T) {
			c := lifecycleCaseOf(t, name)
			f, d, state := c.created(t)
			args := c.config
			for _, change := range c.changes {
				args = with(args, change)
			}
			state = d.update(state, args)
			if _, err := d.destroy(state); err != nil {
				t.Fatalf("destroy: %s", err)
			}

			for _, call := range f.recorded() {
				switch call.Op {
				case "createResource", "updateResource", "putResource", "deleteResource":
					t.Errorf("%s sent %s", name, call.Op)
				}
			}
			if calls := f.callsTo(c.delete); len(calls) != 1 {
				t.Errorf("destroy sent %d %s, want one; the writes were %v", len(calls), c.delete, f.ops())
			}
		})
	}
}
