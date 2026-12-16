package turbot

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

// A secret saved with a pgp_key (#313): the state holds it encrypted, no update ever sends that encrypted text, an
// update that leaves the secret alone leaves it as Guardrails holds it, and a changed secret is planned, hidden, and
// sent. The tests run against the fake Guardrails server with a PGP key made here: no workspace, no keybase.

var testPGP struct {
	once   sync.Once
	entity *openpgp.Entity
	public string // base64 of the public key, as pgp_key takes it
	err    error
}

func testPGPKey(t *testing.T) (*openpgp.Entity, string) {
	t.Helper()
	testPGP.once.Do(func() {
		e, err := openpgp.NewEntity("fleet test", "", "test@example.invalid", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
		if err != nil {
			testPGP.err = err
			return
		}
		var buf bytes.Buffer
		if err := e.Serialize(&buf); err != nil {
			testPGP.err = err
			return
		}
		testPGP.entity, testPGP.public = e, base64.StdEncoding.EncodeToString(buf.Bytes())
	})
	if testPGP.err != nil {
		t.Fatalf("making a test PGP key: %s", testPGP.err)
	}
	return testPGP.entity, testPGP.public
}

// decrypt opens what the provider encrypted with the test key.
func decrypt(t *testing.T, encrypted string) string {
	t.Helper()
	entity, _ := testPGPKey(t)
	raw, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatalf("the state holds %q, which is not base64 encrypted text: %s", encrypted, err)
	}
	md, err := openpgp.ReadMessage(bytes.NewReader(raw), openpgp.EntityList{entity}, nil, nil)
	if err != nil {
		t.Fatalf("the state's value is not encrypted to the pgp_key: %s", err)
	}
	plain, err := io.ReadAll(md.UnverifiedBody)
	if err != nil {
		t.Fatalf("decrypting: %s", err)
	}
	return string(plain)
}

// pgpWatch remembers every encrypted text a state held, so a test can check no request ever carried one.
type pgpWatch struct {
	attrs      []string
	ciphertext map[string]bool
}

func (w *pgpWatch) note(t *testing.T, state map[string]string) {
	t.Helper()
	for _, attr := range w.attrs {
		if v := state[attr]; v != "" {
			w.ciphertext[v] = true
		}
	}
}

func (w *pgpWatch) requireNoneSent(t *testing.T, f *fakeGuardrails) {
	t.Helper()
	if len(w.ciphertext) == 0 {
		t.Fatalf("no encrypted text was seen in any state, so the check proves nothing")
	}
	for _, call := range f.recorded() {
		raw, _ := json.Marshal(call.Variables)
		for c := range w.ciphertext {
			if strings.Contains(string(raw), c) {
				t.Errorf("%s sent the encrypted text the state holds: %s", call.Op, raw)
			}
		}
	}
}

// requireNoClearText fails when any attribute of the state holds one of the secrets in clear.
func requireNoClearText(t *testing.T, when string, state map[string]string, secrets ...string) {
	t.Helper()
	for attr, v := range state {
		for _, secret := range secrets {
			if strings.Contains(v, secret) {
				t.Errorf("%s, %s in state holds the secret in clear: %q", when, attr, v)
			}
		}
	}
}

func stateAttributes(t *testing.T, s *terraform.State, address string) map[string]string {
	t.Helper()
	r := s.RootModule().Resources[address]
	if r == nil || r.Primary == nil {
		t.Fatalf("%s is not in state", address)
	}
	return r.Primary.Attributes
}

// ---- turbot_google_directory

func googleDirectoryPGPConfig(t *testing.T, title, secret string) map[string]interface{} {
	_, key := testPGPKey(t)
	return map[string]interface{}{
		"parent": lifecycleParentAka, "title": title, "profile_id_template": "{{profile.email}}",
		"client_id": "my-client-id", "client_secret": secret, "pgp_key": key,
	}
}

// The issue's steps, through Terraform itself: after each apply the harness plans the same configuration again and
// fails on any change, so each step also shows an unchanged configuration plans nothing.
func TestGoogleDirectoryPGPSecretThroughTerraform(t *testing.T) {
	c := lifecycleCase{resource: "turbot_google_directory"}
	f := c.server(t)
	watch := &pgpWatch{attrs: []string{"client_secret"}, ciphertext: map[string]bool{}}
	const realSecret, newSecret = "the-real-secret", "the-new-secret"

	resource.UnitTest(t, resource.TestCase{
		Providers: f.providers(),
		Steps: []resource.TestStep{{
			Config: c.hcl(googleDirectoryPGPConfig(t, "Google", realSecret)),
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				if got := f.input("createGoogleDirectory")["clientSecret"]; got != realSecret {
					t.Errorf("the create sent clientSecret %v, want the configured secret", got)
				}
				if got := decrypt(t, state["client_secret"]); got != realSecret {
					t.Errorf("the state's client_secret decrypts to %q, want the configured secret", got)
				}
				requireNoClearText(t, "after the create", state, realSecret)
				return nil
			},
		}, {
			// Change only the title: the update leaves the secret out, so Guardrails keeps it.
			Config:    c.hcl(googleDirectoryPGPConfig(t, "Google 2", realSecret)),
			PreConfig: f.forget,
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				requireOps(t, f, "updateGoogleDirectory")
				input := f.input("updateGoogleDirectory")
				if input["title"] != "Google 2" {
					t.Errorf("the update sent title %v, want Google 2", input["title"])
				}
				if got, sent := input["clientSecret"]; sent {
					t.Errorf("changing only the title sent clientSecret %v; an unchanged secret must be left out", got)
				}
				if got := decrypt(t, state["client_secret"]); got != realSecret {
					t.Errorf("after a title change the state's client_secret decrypts to %q, want the configured secret", got)
				}
				requireNoClearText(t, "after the title change", state, realSecret)
				return nil
			},
		}, {
			// Change only the secret: it is planned and the new one reaches Guardrails.
			Config:    c.hcl(googleDirectoryPGPConfig(t, "Google 2", newSecret)),
			PreConfig: f.forget,
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				requireOps(t, f, "updateGoogleDirectory")
				if got := f.input("updateGoogleDirectory")["clientSecret"]; got != newSecret {
					t.Errorf("changing the secret sent clientSecret %v, want the new secret", got)
				}
				if got := decrypt(t, state["client_secret"]); got != newSecret {
					t.Errorf("the state's client_secret decrypts to %q, want the new secret", got)
				}
				requireNoClearText(t, "after the secret change", state, realSecret, newSecret)
				return nil
			},
		}},
		CheckDestroy: func(*terraform.State) error {
			if len(f.callsTo("deleteResource")) != 1 {
				t.Errorf("destroy sent %v", f.ops())
			}
			watch.requireNoneSent(t, f)
			return nil
		},
	})
}

// A changed secret plans a change of client_secret, which is Sensitive, and a recomputed hash; nothing else.
func TestGoogleDirectoryPGPSecretChangeIsPlanned(t *testing.T) {
	c := lifecycleCase{resource: "turbot_google_directory"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(googleDirectoryPGPConfig(t, "Google", "the-real-secret"))
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	if diff := d.plan(state, googleDirectoryPGPConfig(t, "Google", "the-real-secret")); !diff.Empty() {
		t.Errorf("an unchanged configuration plans %v, want no change", changedAttributes(diff))
	}
	diff := d.plan(state, googleDirectoryPGPConfig(t, "Google", "the-new-secret"))
	if got := strings.Join(plannedArguments(diff), ","); got != "client_secret,client_secret_hash" {
		t.Fatalf("changing the secret plans %q, want client_secret,client_secret_hash", got)
	}
	if diff.RequiresNew() {
		t.Errorf("changing the secret must update in place")
	}
	for _, attr := range []string{"client_secret", "client_secret_hash"} {
		if s := c.schema()[attr]; s == nil || !s.Sensitive {
			t.Errorf("%s changes in the plan and must be Sensitive, or the plan prints it", attr)
		}
	}
}

// A state written before the hash existed plans one update, which sends the configured secret (and so repairs one an
// earlier version replaced), and then plans nothing.
func TestGoogleDirectoryPGPSecretOldState(t *testing.T) {
	c := lifecycleCase{resource: "turbot_google_directory"}
	f := c.server(t)
	d := c.driver(t, f)
	config := googleDirectoryPGPConfig(t, "Google", "the-real-secret")
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	delete(state.Attributes, "client_secret_hash")
	f.forget()

	state, err = d.p.Apply(d.info, state, d.plan(state, config))
	if err != nil {
		t.Fatalf("the update an old state plans: %s", err)
	}
	requireOps(t, f, "updateGoogleDirectory")
	if got := f.input("updateGoogleDirectory")["clientSecret"]; got != "the-real-secret" {
		t.Errorf("the update an old state plans sent clientSecret %v, want the configured secret", got)
	}
	if state.Attributes["client_secret_hash"] == "" {
		t.Errorf("the update left no hash in state")
	}
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("after the one update an old state plans, the plan is %v, want no change", changedAttributes(diff))
	}
}

// A failed update of the secret keeps the encrypted one in state, never the new one in clear.
func TestGoogleDirectoryPGPSecretFailedUpdate(t *testing.T) {
	c := lifecycleCase{resource: "turbot_google_directory"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(googleDirectoryPGPConfig(t, "Google", "the-real-secret"))
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.failOn("updateGoogleDirectory", "Forbidden: Insufficient permissions for resource 100")

	after, err := d.p.Apply(d.info, state, d.plan(state, googleDirectoryPGPConfig(t, "Google", "the-new-secret")))

	if err == nil {
		t.Fatalf("the failed update reported no error")
	}
	if after == nil {
		t.Fatalf("the failed update dropped the resource from state")
	}
	requireNoClearText(t, "after a failed update", after.Attributes, "the-real-secret", "the-new-secret")
	if got := decrypt(t, after.Attributes["client_secret"]); got != "the-real-secret" {
		t.Errorf("after a failed update the state's client_secret decrypts to %q, want the old secret", got)
	}
	if after.Attributes["client_secret_hash"] != state.Attributes["client_secret_hash"] {
		t.Errorf("a failed update changed the hash")
	}
}

// ---- turbot_policy_setting

func policySettingPGPConfig(t *testing.T, value, note string) map[string]interface{} {
	_, key := testPGPKey(t)
	config := map[string]interface{}{"type": lifecycleSettingType, "resource": lifecycleParentAka, "note": note, "pgp_key": key}
	if value != "" {
		config["value"] = value
	}
	return config
}

// The issue's steps for a policy setting, through Terraform. The fake replaces the whole setting on an update, as
// Guardrails does, so an update that left the value out would clear it.
func TestPolicySettingPGPValueThroughTerraform(t *testing.T) {
	c := lifecycleCase{resource: "turbot_policy_setting"}
	f := c.server(t)
	watch := &pgpWatch{attrs: []string{"value", "value_source"}, ciphertext: map[string]bool{}}
	const realValue, newValue = "the-real-value", "the-new-value"
	var id string
	held := func(want string) {
		t.Helper()
		if got := f.object(id)["secretValue"]; got != want {
			t.Errorf("Guardrails holds value %v, want %q", got, want)
		}
	}

	resource.UnitTest(t, resource.TestCase{
		Providers: f.providers(),
		Steps: []resource.TestStep{{
			Config: c.hcl(policySettingPGPConfig(t, realValue, "first")),
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				id = state["id"]
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				if got := f.input("createPolicySetting")["value"]; got != realValue {
					t.Errorf("the create sent value %v, want the configured value", got)
				}
				if got := decrypt(t, state["value"]); got != realValue {
					t.Errorf("the state's value decrypts to %q, want the configured value", got)
				}
				requireNoClearText(t, "after the create", state, realValue)
				return nil
			},
		}, {
			// Change only the note: the update carries the value Guardrails holds, never the encrypted one.
			Config:    c.hcl(policySettingPGPConfig(t, realValue, "second")),
			PreConfig: f.forget,
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				requireOps(t, f, "updatePolicySetting")
				if got := f.input("updatePolicySetting")["note"]; got != "second" {
					t.Errorf("the update sent note %v, want second", got)
				}
				held(realValue)
				requireNoClearText(t, "after the note change", state, realValue)
				return nil
			},
		}, {
			// Change only the value: it is planned and the new one reaches Guardrails.
			Config:    c.hcl(policySettingPGPConfig(t, newValue, "second")),
			PreConfig: f.forget,
			Check: func(s *terraform.State) error {
				state := stateAttributes(t, s, c.address())
				watch.note(t, state)
				// each step checks its own requests: the next step's PreConfig forgets them
				watch.requireNoneSent(t, f)
				requireOps(t, f, "updatePolicySetting")
				if got := f.input("updatePolicySetting")["value"]; got != newValue {
					t.Errorf("changing the value sent value %v, want the new value", got)
				}
				held(newValue)
				if got := decrypt(t, state["value"]); got != newValue {
					t.Errorf("the state's value decrypts to %q, want the new value", got)
				}
				requireNoClearText(t, "after the value change", state, realValue, newValue)
				return nil
			},
		}},
		CheckDestroy: func(*terraform.State) error {
			if len(f.callsTo("deletePolicySetting")) != 1 {
				t.Errorf("destroy sent %v", f.ops())
			}
			watch.requireNoneSent(t, f)
			return nil
		},
	})
}

// A changed value is planned without printing it: the value itself shows no change, and what does change is Sensitive.
func TestPolicySettingPGPValueChangeIsPlannedHidden(t *testing.T) {
	c := lifecycleCase{resource: "turbot_policy_setting"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(policySettingPGPConfig(t, "the-real-value", "first"))
	if err != nil {
		t.Fatalf("create: %s", err)
	}

	if diff := d.plan(state, policySettingPGPConfig(t, "the-real-value", "first")); !diff.Empty() {
		t.Errorf("an unchanged configuration plans %v, want no change", changedAttributes(diff))
	}
	if got := strings.Join(plannedArguments(d.plan(state, policySettingPGPConfig(t, "the-real-value", "second"))), ","); got != "note" {
		t.Errorf("changing only the note plans %q, want note", got)
	}
	diff := d.plan(state, policySettingPGPConfig(t, "the-new-value", "first"))
	if got := strings.Join(plannedArguments(diff), ","); got != "value_hash,value_source" {
		t.Fatalf("changing the value plans %q, want value_hash,value_source", got)
	}
	for name, attr := range diff.Attributes {
		if s := c.schema()[name]; strings.Contains(attr.New, "the-new-value") && (s == nil || !s.Sensitive) {
			t.Errorf("the plan prints the new value in %s", name)
		}
	}
}

// A state written before the hash existed plans one update, which sends the configured value, and then plans nothing.
func TestPolicySettingPGPValueOldState(t *testing.T) {
	c := lifecycleCase{resource: "turbot_policy_setting"}
	f := c.server(t)
	d := c.driver(t, f)
	config := policySettingPGPConfig(t, "the-real-value", "first")
	state, err := d.create(config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	delete(state.Attributes, "value_hash")
	f.forget()

	state, err = d.p.Apply(d.info, state, d.plan(state, config))
	if err != nil {
		t.Fatalf("the update an old state plans: %s", err)
	}
	requireOps(t, f, "updatePolicySetting")
	if got := f.input("updatePolicySetting")["value"]; got != "the-real-value" {
		t.Errorf("the update an old state plans sent value %v, want the configured value", got)
	}
	requireNoClearText(t, "after the update", state.Attributes, "the-real-value")
	if diff := d.plan(state, config); !diff.Empty() {
		t.Errorf("after the one update an old state plans, the plan is %v, want no change", changedAttributes(diff))
	}
}

// A setting that moves from a value to a template sends neither the value nor the encrypted text.
func TestPolicySettingPGPValueRemoved(t *testing.T) {
	c := lifecycleCase{resource: "turbot_policy_setting"}
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(policySettingPGPConfig(t, "the-real-value", "first"))
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.forget()
	config := policySettingPGPConfig(t, "", "first")
	config["template"] = "{{ $.name }}"

	state, err = d.p.Apply(d.info, state, d.plan(state, config))
	if err != nil {
		t.Fatalf("update: %s", err)
	}
	requireOps(t, f, "updatePolicySetting")
	input := f.input("updatePolicySetting")
	for _, key := range []string{"value", "valueSource"} {
		if got, sent := input[key]; sent {
			t.Errorf("moving to a template sent %s %v", key, got)
		}
	}
	if input["template"] != "{{ $.name }}" {
		t.Errorf("the update sent template %v", input["template"])
	}
	if state.Attributes["value_hash"] != "" {
		t.Errorf("the state keeps a hash of a value the configuration no longer sets")
	}
}

// The test key works with the provider's own encryption, so a failure above is the provider's and not the key's.
func TestPGPTestKeyRoundTrips(t *testing.T) {
	_, key := testPGPKey(t)
	fingerprint, encrypted, err := helpers.EncryptValue(key, "x")
	if err != nil || fingerprint == "" {
		t.Fatalf("encrypting with the test key: %v", err)
	}
	if got := decrypt(t, encrypted); got != "x" {
		t.Fatalf("round trip gave %q", got)
	}
}
