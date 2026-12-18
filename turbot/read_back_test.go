package turbot

import (
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// What a refresh reads back, so that a change made outside Terraform shows in the next plan: the issuer of a SAML
// directory, the tags and akas of a file, and the akas of a resource. They run the whole provider against the fake
// Guardrails server (fake_guardrails_test.go): no workspace and no credentials.

// setTurbotMetadata puts a value on the turbot metadata of a stored object, as a person would in the console.
func (f *fakeGuardrails) setTurbotMetadata(id, key string, value interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj := f.objects[f.resolve(id)]
	if obj == nil {
		f.t.Fatalf("fake Guardrails: set turbot.%s on %s: no such object", key, id)
	}
	obj["turbot"].(map[string]interface{})[key] = value
}

func lifecycleCaseOf(t *testing.T, resource string) lifecycleCase {
	t.Helper()
	for _, c := range lifecycleCases() {
		if c.resource == resource {
			return c
		}
	}
	t.Fatalf("no lifecycle case for %s", resource)
	return lifecycleCase{}
}

func samlReadBackConfig(extra map[string]interface{}) map[string]interface{} {
	config := map[string]interface{}{
		"parent": lifecycleParentAka, "title": "saml", "entry_point": "https://idp.example.com/sso",
		"certificate": "CERT", "profile_id_template": "{{profile.email}}",
	}
	for k, v := range extra {
		config[k] = v
	}
	return config
}

// refreshed reads the object again and fails the test when the read does.
func (d *lifecycleDriver) refreshed(state *terraform.InstanceState) *terraform.InstanceState {
	d.t.Helper()
	after, err := d.refresh(state)
	if err != nil || after == nil {
		d.t.Fatalf("read: %v, %v", after, err)
	}
	return after
}

func requirePlanned(t *testing.T, d *lifecycleDriver, state *terraform.InstanceState, config map[string]interface{}, want ...string) {
	t.Helper()
	sort.Strings(want)
	if got := plannedArguments(d.plan(state, config)); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("the plan changes %v, want %v", got, want)
	}
}

func TestSamlIssuerChangedOutsideTerraformShowsInThePlan(t *testing.T) {
	c := lifecycleCase{resource: "turbot_saml_directory"}
	config := samlReadBackConfig(map[string]interface{}{"issuer": "example"})
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	state = d.refreshed(state)
	requirePlanned(t, d, state, config)

	f.set(state.ID, "issuer", "changed-in-the-console")
	state = d.refreshed(state)
	if got := state.Attributes["issuer"]; got != "changed-in-the-console" {
		t.Fatalf("the read left issuer as %q", got)
	}
	requirePlanned(t, d, state, config, "issuer")

	// Applying the plan puts the configured issuer back.
	f.forget()
	updated, err := d.p.Apply(d.info, state, d.plan(state, config))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	requireOps(t, f, "updateSamlDirectory")
	if got := f.input("updateSamlDirectory")["issuer"]; got != "example" {
		t.Errorf("the update sent issuer %v, want example", got)
	}
	requirePlanned(t, d, d.refreshed(updated), config)
}

// A configuration that leaves the issuer out plans no change, whatever Guardrails holds.
func TestSamlIssuerLeftOutOfTheConfigurationPlansNoChange(t *testing.T) {
	c := lifecycleCase{resource: "turbot_saml_directory"}
	config := samlReadBackConfig(nil)
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requirePlanned(t, d, d.refreshed(state), config)

	f.set(state.ID, "issuer", "set-in-the-console")
	state = d.refreshed(state)
	requirePlanned(t, d, state, config)
	if got := state.Attributes["issuer"]; got != "set-in-the-console" {
		t.Errorf("the read left issuer as %q, want what Guardrails holds", got)
	}
}

// After an import, a configuration with the same issuer plans no change to it.
func TestSamlImportBringsBackTheIssuer(t *testing.T) {
	c := lifecycleCase{resource: "turbot_saml_directory"}
	config := samlReadBackConfig(map[string]interface{}{"issuer": "example"})
	f := c.server(t)
	d := c.driver(t, f)
	created, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.forget()

	imported, err := d.p.ImportState(d.info, created.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state := d.refreshed(imported[0])

	if got := state.Attributes["issuer"]; got != "example" {
		t.Errorf("after an import, issuer is %q, want example", got)
	}
	requirePlanned(t, d, state, config)
	requireOps(t, f)
}

// readBackCases are the resources whose akas are read back, with a configuration that sets some and one that sets none.
func readBackCases(t *testing.T) []struct {
	c      lifecycleCase
	update string
} {
	return []struct {
		c      lifecycleCase
		update string
	}{
		{lifecycleCaseOf(t, "turbot_file"), "putResource"},
		{lifecycleCaseOf(t, "turbot_resource"), "updateResource"},
	}
}

func TestConfiguredAkasAreReadBack(t *testing.T) {
	for _, tc := range readBackCases(t) {
		tc := tc
		t.Run(tc.c.resource, func(t *testing.T) {
			c := tc.c
			twoAkas := []interface{}{"tmod:@turbot/test#/first", "tmod:@turbot/test#/second"}
			config := with(c.config, lifecycleChange{arg: "akas", value: twoAkas})
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			// Guardrails keeps the akas of its own beside the configured ones, as it does for an ARN.
			f.setTurbotMetadata(state.ID, "akas", []interface{}{"arn:aws:s3:::bucket", twoAkas[0], twoAkas[1]})
			state = d.refreshed(state)
			if got := state.Attributes["akas.#"]; got != "2" {
				t.Fatalf("the read kept %s akas, want the 2 configured: %v", got, state.Attributes)
			}
			// An aka Guardrails added by itself never shows as a change.
			requirePlanned(t, d, state, config)

			// A configured aka that has gone does.
			f.setTurbotMetadata(state.ID, "akas", []interface{}{"arn:aws:s3:::bucket", twoAkas[0]})
			state = d.refreshed(state)
			requirePlanned(t, d, state, config, "akas")

			// Applying puts it back.
			f.forget()
			updated, err := d.p.Apply(d.info, state, d.plan(state, config))
			if err != nil {
				t.Fatalf("update: %s", err)
			}
			if got := f.input(tc.update)["akas"]; !jsonEqual(got, twoAkas) {
				t.Errorf("the update sent akas %v, want %v", got, twoAkas)
			}
			requirePlanned(t, d, d.refreshed(updated), config)
		})
	}
}

// A configuration that sets no akas plans no change, whatever akas Guardrails holds.
func TestAkasLeftOutOfTheConfigurationPlanNoChange(t *testing.T) {
	for _, tc := range readBackCases(t) {
		tc := tc
		t.Run(tc.c.resource, func(t *testing.T) {
			c := tc.c
			config := without(c.config, "akas")
			f := c.server(t)
			d := c.driver(t, f)
			state, err := d.create(config)
			if err != nil {
				t.Fatalf("create: %s", err)
			}
			f.setTurbotMetadata(state.ID, "akas", []interface{}{"arn:aws:s3:::bucket", "tmod:@turbot/test#/added"})

			state = d.refreshed(state)

			if got := state.Attributes["akas.#"]; got != "" && got != "0" {
				t.Errorf("the read stored %s akas for a configuration that has none", got)
			}
			requirePlanned(t, d, state, config)
		})
	}
}

func TestFileTagsChangedOutsideTerraformShowInThePlan(t *testing.T) {
	c := lifecycleCaseOf(t, "turbot_file")
	config := c.config // tags {"team": "ops"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	requirePlanned(t, d, d.refreshed(state), config)

	// A tag added outside Terraform is in state after the refresh and not in the configuration, so the update removes it
	// as it removes any tag the configuration dropped: it sends it as null.
	for name, drift := range map[string]struct{ remote, sent map[string]interface{} }{
		"changed": {map[string]interface{}{"team": "someone-else"}, config["tags"].(map[string]interface{})},
		"added":   {map[string]interface{}{"team": "ops", "env": "prod"}, map[string]interface{}{"team": "ops", "env": nil}},
		"removed": {map[string]interface{}{}, config["tags"].(map[string]interface{})},
	} {
		remote, sent := drift.remote, drift.sent
		f.setTurbotMetadata(state.ID, "tags", remote)
		drifted := d.refreshed(state)
		requirePlanned(t, d, drifted, config, "tags")

		f.forget()
		updated, err := d.p.Apply(d.info, drifted, d.plan(drifted, config))
		if err != nil {
			t.Fatalf("%s: update: %s", name, err)
		}
		if got := f.input("putResource")["tags"]; !jsonEqual(got, sent) {
			t.Errorf("%s: the update sent tags %v, want %v", name, got, sent)
		}
		requirePlanned(t, d, d.refreshed(updated), config)
	}
}

// A file whose configuration sets no tags plans no change, whatever tags Guardrails holds.
func TestFileTagsLeftOutOfTheConfigurationPlanNoChange(t *testing.T) {
	c := lifecycleCaseOf(t, "turbot_file")
	config := without(c.config, "tags")
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.setTurbotMetadata(state.ID, "tags", map[string]interface{}{"team": "set-in-the-console"})

	state = d.refreshed(state)

	requirePlanned(t, d, state, config)
}

// An imported file keeps the tags Guardrails holds, so a configuration with the same tags plans no change to them.
func TestFileImportThenPlanShowsNoTagChange(t *testing.T) {
	c := lifecycleCaseOf(t, "turbot_file")
	f, d, created := c.created(t)

	imported, err := d.p.ImportState(d.info, created.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state := d.refreshed(imported[0])

	if got := state.Attributes["tags.team"]; got != "ops" {
		t.Errorf("after an import, tags.team is %q, want ops", got)
	}
	if got := plannedArguments(d.plan(state, c.config)); strings.Contains(strings.Join(got, ","), "tags") {
		t.Errorf("planning after an import changes %v, want no tags", got)
	}
	requireOps(t, f)
}
