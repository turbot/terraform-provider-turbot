package turbot

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/resource"
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
)

// The lifecycle tests of the resources that manage who can sign in and what they can do. Each runs the whole life of a
// resource, create, read, update, delete and import, against the fake Guardrails server (fake_guardrails_test.go) in
// the test: no workspace and no credentials. The resources and what each sends are in identity_lifecycle_cases_test.go.
//
// The tests pin what each resource sends TODAY. Where the mutation changes (#263 moves the profile and the directory
// deletes to their own mutations), the expectation in the case changes with it: that is how the move is proven.

// lifecycleChange is one argument changed in place, on top of every change before it.
type lifecycleChange struct {
	arg   string      // the Terraform argument
	value interface{} // its new value
	// sent is the key of the update input that carries the argument, and want what that key must hold.
	sent string
	want interface{}
	// notSent is set when the update does not carry the argument today: Terraform plans an update for the change, the
	// provider sends none of it, and the next read brings back the old value, so the plan never settles. The test
	// pins that, and the pull request that adds it reports it as a fault.
	notSent bool
}

type lifecycleCase struct {
	resource string // the registered name
	// What each operation sends. An empty update means the resource has none: every change replaces it.
	create, update, delete string
	// config is the arguments of the first apply.
	config map[string]interface{}
	// createInput is the whole input variable the create must send.
	createInput map[string]interface{}
	// attrs are attributes the state must hold after the create.
	attrs map[string]string
	// changes are the arguments that change in place. updateInput is the whole input the last update must send, with
	// every change in place.
	changes     []lifecycleChange
	updateInput map[string]interface{}
	// replace names the arguments whose change plans a replacement.
	replace map[string]interface{}
	// deleteKey is the key of the delete input that names the object: id, or activation.
	deleteKey string
	// secrets are the sensitive arguments and their configured values.
	secrets map[string]string
	// notRead are the arguments an import cannot bring back: Guardrails never returns them, or the provider does not
	// read them. The test names each one and shows planning the same configuration after an import offers to set them.
	notRead []string
	// importOnly are the arguments the imported state differs in from the state a create wrote, for a reason the case
	// gives. They are left out of the import comparison, never silently.
	importIgnore []string
	// fixtures put the objects the configuration points at on the fake server, and say which ids they were given.
	fixtures func(f *fakeGuardrails)
}

func (c lifecycleCase) address() string { return c.resource + ".test" }

// hclArg writes a value the way a configuration holds it.
func hclArg(v interface{}) string {
	switch v := v.(type) {
	case string:
		return strconv.Quote(strings.NewReplacer("${", "$${", "%{", "%%{").Replace(v))
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case []interface{}:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, hclArg(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, strconv.Quote(k)+" = "+hclArg(v[k]))
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	panic(fmt.Sprintf("hclArg: no way to write %T", v))
}

func (c lifecycleCase) hcl(args map[string]interface{}) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "resource %q \"test\" {\n", c.resource)
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s = %s\n", k, hclArg(args[k]))
	}
	b.WriteString("}\n")
	return b.String()
}

// with is the arguments with these changed.
func with(args map[string]interface{}, changes ...lifecycleChange) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range args {
		out[k] = v
	}
	for _, change := range changes {
		out[change.arg] = change.value
	}
	return out
}

// server is a fake with the objects the case needs on it.
func (c lifecycleCase) server(t *testing.T) *fakeGuardrails {
	f := newFakeGuardrails(t)
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": "tmod:@turbot/turbot#/resource/types/turbot"},
		"turbot": map[string]interface{}{"id": lifecycleParentID, "akas": []interface{}{lifecycleParentAka}},
	})
	if c.fixtures != nil {
		c.fixtures(f)
	}
	return f
}

const (
	lifecycleParentID  = "100"
	lifecycleParentAka = "tmod:@turbot/turbot#/"
)

// providers is the provider the Terraform test harness runs, configured to talk to the fake.
func (f *fakeGuardrails) providers() map[string]terraform.ResourceProvider {
	return map[string]terraform.ResourceProvider{"turbot": f.provider()}
}

func (f *fakeGuardrails) provider() *schema.Provider {
	p := Provider().(*schema.Provider)
	p.ConfigureFunc = func(*schema.ResourceData) (interface{}, error) { return f.client(), nil }
	return p
}

// A resource's own provider calls, the way Terraform makes them, for the tests that need to see one step at a time.
type lifecycleDriver struct {
	t    *testing.T
	p    *schema.Provider
	info *terraform.InstanceInfo
}

func (c lifecycleCase) driver(t *testing.T, f *fakeGuardrails) *lifecycleDriver {
	t.Helper()
	p := f.provider()
	if err := p.Configure(terraform.NewResourceConfigRaw(nil)); err != nil {
		t.Fatalf("configuring the provider: %s", err)
	}
	return &lifecycleDriver{t: t, p: p, info: &terraform.InstanceInfo{Type: c.resource}}
}

func (d *lifecycleDriver) plan(state *terraform.InstanceState, args map[string]interface{}) *terraform.InstanceDiff {
	d.t.Helper()
	config := terraform.NewResourceConfigRaw(args)
	if _, errs := d.p.ValidateResource(d.info.Type, config); len(errs) > 0 {
		d.t.Fatalf("the configuration is not valid: %v", errs)
	}
	diff, err := d.p.Diff(d.info, state, config)
	if err != nil {
		d.t.Fatalf("planning: %s", err)
	}
	return diff
}

// create plans and applies a first apply.
func (d *lifecycleDriver) create(args map[string]interface{}) (*terraform.InstanceState, error) {
	d.t.Helper()
	return d.p.Apply(d.info, nil, d.plan(nil, args))
}

func (d *lifecycleDriver) destroy(state *terraform.InstanceState) (*terraform.InstanceState, error) {
	return d.p.Apply(d.info, state, &terraform.InstanceDiff{Destroy: true})
}

// refresh reads the object again, as the plan that follows would. A nil state comes back when the object is gone.
func (d *lifecycleDriver) refresh(state *terraform.InstanceState) (*terraform.InstanceState, error) {
	return d.p.Refresh(d.info, state)
}

// changed lists the attributes a diff would set, sorted.
func changedAttributes(diff *terraform.InstanceDiff) []string {
	if diff == nil {
		return nil
	}
	var names []string
	for name, attr := range diff.Attributes {
		if attr.NewComputed || attr.Old != attr.New || attr.NewRemoved {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// plannedArguments is the arguments a diff would change, without the nested keys: tags.% is tags.
func plannedArguments(diff *terraform.InstanceDiff) []string {
	seen := map[string]bool{}
	for _, name := range changedAttributes(diff) {
		seen[strings.SplitN(name, ".", 2)[0]] = true
	}
	var names []string
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func requireInput(t *testing.T, f *fakeGuardrails, op string, want map[string]interface{}) {
	t.Helper()
	calls := f.callsTo(op)
	if len(calls) == 0 {
		t.Fatalf("no %s was sent; the writes were %v", op, f.ops())
	}
	got := f.input(op)
	if !jsonEqual(got, want) {
		t.Fatalf("%s sent\n%s\nwant\n%s", op, prettyJSON(got), prettyJSON(want))
	}
}

func requireOps(t *testing.T, f *fakeGuardrails, want ...string) {
	t.Helper()
	got := f.ops()
	if len(got) != len(want) || (len(want) > 0 && strings.Join(got, ",") != strings.Join(want, ",")) {
		t.Fatalf("writes sent %v, want %v", got, want)
	}
}

// The first read of the fake after a create finds the id of what it made: the one id not on the server before.
func lifecycleID(f *fakeGuardrails, before []string) string {
	known := map[string]bool{}
	for _, id := range before {
		known[id] = true
	}
	for _, id := range f.ids() {
		if !known[id] {
			return id
		}
	}
	return ""
}

func TestIdentityLifecycle(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			f := c.server(t)
			before := f.ids()
			var id string

			steps := []resource.TestStep{{
				Config: c.hcl(c.config),
				Check: func(*terraform.State) error {
					id = lifecycleID(f, before)
					if id == "" {
						return fmt.Errorf("nothing was created; the writes were %v", f.ops())
					}
					if got := f.ops(); len(got) != 1 || got[0] != c.create {
						return fmt.Errorf("create sent %v, want [%s]", got, c.create)
					}
					if got := f.input(c.create); !jsonEqual(got, c.createInput) {
						return fmt.Errorf("%s sent\n%s\nwant\n%s", c.create, prettyJSON(got), prettyJSON(c.createInput))
					}
					return nil
				},
			}, {
				// Read: a refresh and a plan of the same configuration, which the harness runs after the create and
				// every update, finds nothing to change. This step asks again after a read of its own.
				Config:   c.hcl(c.config),
				PlanOnly: true,
			}}
			steps[0].Check = resource.ComposeTestCheckFunc(append([]resource.TestCheckFunc{steps[0].Check}, attrChecks(c.address(), c.attrs)...)...)

			// Update: each argument that can change in place, one after the other. Every step sends the one update
			// mutation and no other write.
			if c.update != "" {
				args := c.config
				for i, change := range c.changes {
					i, change := i, change
					args = with(args, change)
					steps = append(steps, resource.TestStep{
						Config:             c.hcl(args),
						ExpectNonEmptyPlan: change.notSent,
						PreConfig:          f.forget,
						Check: func(*terraform.State) error {
							if got := f.ops(); len(got) != 1 || got[0] != c.update {
								return fmt.Errorf("changing %s sent %v, want [%s]", change.arg, got, c.update)
							}
							input := f.input(c.update)
							if input["id"] != id {
								return fmt.Errorf("%s was sent for %v, want %s", c.update, input["id"], id)
							}
							if !change.notSent && !jsonEqual(fakeLookup(input, change.sent), change.want) {
								return fmt.Errorf("changing %s: %s sent %s = %s, want %s", change.arg, c.update, change.sent,
									prettyJSON(fakeLookup(input, change.sent)), prettyJSON(change.want))
							}
							// With every change in place, the update carries the whole of what the resource sends.
							if i == len(c.changes)-1 && !jsonEqual(input, withID(c.updateInput, id)) {
								return fmt.Errorf("the last update sent\n%s\nwant\n%s", prettyJSON(input), prettyJSON(withID(c.updateInput, id)))
							}
							return nil
						},
					})
				}
			}

			// Import: the state an import builds holds what the state of a create holds.
			steps = append(steps, resource.TestStep{
				ResourceName:            c.address(),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: append(append([]string{}, c.notRead...), c.importIgnore...),
			})

			resource.UnitTest(t, resource.TestCase{
				Providers: f.providers(),
				Steps:     steps,
				CheckDestroy: func(*terraform.State) error {
					calls := f.callsTo(c.delete)
					if len(calls) != 1 {
						return fmt.Errorf("destroy sent %d %s, want one; the writes were %v", len(calls), c.delete, f.ops())
					}
					key := c.deleteKey
					input, _ := calls[0].Variables["input"].(map[string]interface{})
					if input[key] != id || len(input) != 1 {
						return fmt.Errorf("%s sent %v, want {%s: %s}", c.delete, input, key, id)
					}
					if f.has(id) {
						return fmt.Errorf("%s is still on the server after the destroy", id)
					}
					return nil
				},
			})
		})
	}
}

// withID is an update input with the id the server gave the object.
func withID(input map[string]interface{}, id string) map[string]interface{} {
	out := map[string]interface{}{"id": id}
	for k, v := range input {
		out[k] = v
	}
	return out
}

func attrChecks(address string, attrs map[string]string) []resource.TestCheckFunc {
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var checks []resource.TestCheckFunc
	for _, k := range keys {
		checks = append(checks, resource.TestCheckResourceAttr(address, k, attrs[k]))
	}
	return checks
}
