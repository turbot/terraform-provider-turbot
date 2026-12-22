package turbot

import (
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// The three checks Guardrails makes on a sign-in response: required_signed_authentication_response,
// required_signed_assertion_response and strict_audience_validation. They run the whole provider against the fake
// Guardrails server (fake_guardrails_test.go): no workspace and no credentials.

var samlResponseChecks = map[string]string{
	"required_signed_authentication_response": "requiredSignedAuthenticationResponse",
	"required_signed_assertion_response":      "requiredSignedAssertionResponse",
	"strict_audience_validation":              "strictAudienceValidation",
}

func samlResponseChecksCase(t *testing.T, config map[string]interface{}) (*fakeGuardrails, *lifecycleDriver, *terraform.InstanceState) {
	t.Helper()
	c := lifecycleCase{resource: "turbot_saml_directory"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	return f, d, d.refreshed(state)
}

// A check the configuration sets is sent on create, false included, and an unset one is not sent.
func TestSamlResponseChecksAreSentOnCreateWhenSet(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]interface{}
		want   map[string]interface{}
	}{
		{"all on", map[string]interface{}{
			"required_signed_authentication_response": true, "required_signed_assertion_response": true, "strict_audience_validation": true,
		}, map[string]interface{}{
			"requiredSignedAuthenticationResponse": true, "requiredSignedAssertionResponse": true, "strictAudienceValidation": true,
		}},
		{"false is sent", map[string]interface{}{"strict_audience_validation": false, "required_signed_assertion_response": true},
			map[string]interface{}{"strictAudienceValidation": false, "requiredSignedAssertionResponse": true}},
		{"none set", nil, map[string]interface{}{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, state := samlResponseChecksCase(t, samlReadBackConfig(tc.config))
			input := f.input("createSamlDirectory")
			for arg, key := range samlResponseChecks {
				got, sent := input[key]
				want, wanted := tc.want[key]
				if sent != wanted || (sent && got != want) {
					t.Errorf("create sent %s = %v (sent: %v), want %v (sent: %v)", key, got, sent, want, wanted)
				}
				// What Guardrails holds is what state holds, and an unset check reads back as off.
				wantState := "false"
				if wanted && want == true {
					wantState = "true"
				}
				if got := state.Attributes[arg]; got != wantState {
					t.Errorf("state %s = %q, want %q", arg, got, wantState)
				}
			}
		})
	}
}

// Each check can be turned off and on again, and the next plan shows no change.
func TestSamlResponseChecksTurnOffAndOn(t *testing.T) {
	for arg, key := range samlResponseChecks {
		arg, key := arg, key
		t.Run(arg, func(t *testing.T) {
			config := samlReadBackConfig(map[string]interface{}{arg: true})
			f, d, state := samlResponseChecksCase(t, config)
			requirePlanned(t, d, state, config)

			for _, value := range []bool{false, true} {
				config = samlReadBackConfig(map[string]interface{}{arg: value})
				requirePlanned(t, d, state, config, arg)
				f.forget()
				updated, err := d.p.Apply(d.info, state, d.plan(state, config))
				if err != nil {
					t.Fatalf("update to %v: %s", value, err)
				}
				// Only the check that changed is sent, false included, beside what an update always carries.
				input := f.input("updateSamlDirectory")
				for _, other := range samlResponseChecks {
					v, sent := input[other]
					if other == key && (!sent || v != value) {
						t.Errorf("the update sent %s = %v (sent: %v), want %v", key, v, sent, value)
					}
					if other != key && sent {
						t.Errorf("the update sent %s = %v, which did not change", other, v)
					}
				}
				state = d.refreshed(updated)
				requirePlanned(t, d, state, config)
			}
		})
	}
}

// A configuration that leaves them out plans no change whatever Guardrails holds, and an update of another argument
// sends none of them.
func TestSamlResponseChecksLeftOutPlanNoChangeAndAreNeverSent(t *testing.T) {
	config := samlReadBackConfig(nil)
	f, d, state := samlResponseChecksCase(t, config)

	// Someone turns two of them on in the console.
	f.set(state.ID, "requiredSignedAssertionResponse", true)
	f.set(state.ID, "strictAudienceValidation", true)
	state = d.refreshed(state)
	requirePlanned(t, d, state, config)
	if got := state.Attributes["strict_audience_validation"]; got != "true" {
		t.Errorf("the read left strict_audience_validation as %q, want what Guardrails holds", got)
	}

	// Another argument changes: the update sends none of the three.
	changed := samlReadBackConfig(map[string]interface{}{"title": "saml 2"})
	f.forget()
	updated, err := d.p.Apply(d.info, state, d.plan(state, changed))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	input := f.input("updateSamlDirectory")
	if input == nil || input["title"] != "saml 2" {
		t.Fatalf("the update sent %v", input)
	}
	for _, key := range samlResponseChecks {
		if v, sent := input[key]; sent {
			t.Errorf("the update sent %s = %v, want none of the three", key, v)
		}
	}
	// And Guardrails still holds what the console set.
	state = d.refreshed(updated)
	for _, arg := range []string{"required_signed_assertion_response", "strict_audience_validation"} {
		if got := state.Attributes[arg]; got != "true" {
			t.Errorf("after the update %s = %q, want true", arg, got)
		}
	}
}

// State written before the three arguments existed has none of them: planning a configuration that leaves them out
// shows no change, and one that sets one shows only that one.
func TestSamlResponseChecksAbsentFromOldStatePlanNoChange(t *testing.T) {
	config := samlReadBackConfig(nil)
	f, d, state := samlResponseChecksCase(t, config)
	f.set(state.ID, "strictAudienceValidation", true)
	for arg := range samlResponseChecks {
		delete(state.Attributes, arg)
	}

	state = d.refreshed(state)

	requirePlanned(t, d, state, config)
	requirePlanned(t, d, state, samlReadBackConfig(map[string]interface{}{"strict_audience_validation": false}), "strict_audience_validation")
}

// When the configuration sets one and someone changes it in the console, the next plan shows the difference, and
// applying puts it back.
func TestSamlResponseCheckChangedInTheConsoleShowsInThePlan(t *testing.T) {
	config := samlReadBackConfig(map[string]interface{}{"required_signed_authentication_response": true})
	f, d, state := samlResponseChecksCase(t, config)
	requirePlanned(t, d, state, config)

	f.set(state.ID, "requiredSignedAuthenticationResponse", false)
	state = d.refreshed(state)
	if got := state.Attributes["required_signed_authentication_response"]; got != "false" {
		t.Fatalf("the read left required_signed_authentication_response as %q", got)
	}
	requirePlanned(t, d, state, config, "required_signed_authentication_response")

	f.forget()
	updated, err := d.p.Apply(d.info, state, d.plan(state, config))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	if got := f.input("updateSamlDirectory")["requiredSignedAuthenticationResponse"]; got != true {
		t.Errorf("the update sent %v, want true", got)
	}
	requirePlanned(t, d, d.refreshed(updated), config)
}

// An import brings back all three, and a configuration that sets them plans no change.
func TestSamlImportBringsBackTheResponseChecks(t *testing.T) {
	config := samlReadBackConfig(map[string]interface{}{
		"required_signed_authentication_response": true, "required_signed_assertion_response": false, "strict_audience_validation": true,
	})
	f, d, created := samlResponseChecksCase(t, config)
	f.forget()

	imported, err := d.p.ImportState(d.info, created.ID)
	if err != nil || len(imported) != 1 {
		t.Fatalf("import: %v, %v", imported, err)
	}
	state := d.refreshed(imported[0])

	for arg, want := range map[string]string{
		"required_signed_authentication_response": "true", "required_signed_assertion_response": "false", "strict_audience_validation": "true",
	} {
		if got := state.Attributes[arg]; got != want {
			t.Errorf("after an import, %s is %q, want %s", arg, got, want)
		}
	}
	requirePlanned(t, d, state, config)
	requireOps(t, f)
}
