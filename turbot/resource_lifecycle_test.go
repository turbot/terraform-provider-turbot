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

// The lifecycle tests of the resources. Each runs the whole life of a resource, create, read, update, delete and
// import, against the fake Guardrails server (fake_guardrails_test.go) in the test: no workspace and no credentials.
// The resources and what each sends are in identity_lifecycle_cases_test.go (who can sign in and what they can do) and
// platform_lifecycle_cases_test.go (the rest that fit this table, the mute of a control and a mod included).
// special_lifecycle_test.go holds the tests of what the table cannot say: the two attachments and the shadow resource,
// whose life is not a create, an update and a delete of one object, the waits and faults of a mod and a mute, the full_data
// and full_metadata of a resource, and a policy setting that holds a template. It uses the same fake and the same driver.
//
// The tests pin what each resource sends TODAY. Where the mutation changes (#263 moves the profile and the directory
// deletes to their own mutations), the expectation in the case changes with it: that is how the move is proven.

// lifecycleCases is every resource this table covers.
func lifecycleCases() []lifecycleCase {
	return append(identityLifecycleCases(), platformLifecycleCases()...)
}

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
	// settles is set with notSent when the plan still settles, because the argument is never read back: the state
	// keeps what the configuration says.
	settles bool
	// also is a write the update sends before its own, and alsoInput the whole input it must carry, with the id the
	// server gave the object (the file moves to its new parent with updateResource, then puts its content).
	also      string
	alsoInput map[string]interface{}
}

// lifecycleRemoval is an argument removed from the configuration, and what the update sends for it.
type lifecycleRemoval struct {
	arg  string
	sent string      // the key of the update input that carries it
	want interface{} // what that key must hold: the empty value Guardrails takes
}

type lifecycleCase struct {
	resource string // the registered name
	// What each operation sends. An empty update means the resource has none: every change replaces it.
	create, update, delete string
	// config is the arguments of the first apply.
	config map[string]interface{}
	// createInput is the whole input variable the create must send.
	createInput map[string]interface{}
	// changes are the arguments that change in place. updateInput is the whole input the last update must send, with
	// every change in place.
	changes     []lifecycleChange
	updateInput map[string]interface{}
	// replace names the arguments whose change plans a replacement.
	replace map[string]interface{}
	// refused names the arguments Guardrails cannot update, with a new value for each: planning a change to one of an
	// existing resource is an error that names it, and nothing is replaced. Creating and importing take them as ever.
	refused map[string]interface{}
	// removals are the arguments Guardrails clears when the update sends an empty value: removing one from the
	// configuration sends it, and the next plan shows no change (resource_removal_test.go).
	removals []lifecycleRemoval
	// unremovable are the arguments Guardrails ignores an empty value for: removing one from the configuration is
	// refused at plan time, by name, and nothing is sent. Each is in config.
	unremovable []string
	// deleteKey is the key that names the object in the delete: id, or activation. A delete with no input variable
	// (deleteSmartFolder(input: {id: $id})) carries it as a variable of its own.
	deleteKey string
	// read is the root field of the read, which the error test makes fail. It is resource unless the case says.
	read string
	// secrets are the sensitive arguments and their configured values.
	secrets map[string]string
	// notRead are the arguments an import cannot bring back: Guardrails never returns them, or the provider does not
	// read them. The test names each one and shows planning the same configuration after an import offers to set them.
	notRead []string
	// importIgnore are the arguments the imported state holds differently from the state a create wrote, for a reason the
	// case gives. The import comparison leaves them out, and afterImport says what the state holds for each instead.
	importIgnore []string
	afterImport  map[string]string
	// skip names the arguments no test changes, and why: a deprecated argument the provider never sends, or one a fault
	// stops from working. The test of the cases fails for an argument that is in none of config, changes, replace and skip.
	skip map[string]string
	// fixtures put the objects the configuration points at on the fake server.
	fixtures func(f *fakeGuardrails)
	// setup runs before each test of the case, for what the resource keeps outside the server.
	setup func(t *testing.T)
	// existing is the id of the object the resource acts on when Guardrails already has it and the resource only
	// changes it (a control is muted, not made), and keepsObject says the delete leaves that object on the server.
	existing    string
	keepsObject bool
	// updateHasNoID is set when the update names the object by something other than an id (installMod names the mod).
	updateHasNoID bool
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
	if c.setup != nil {
		c.setup(t)
	}
	f := newFakeGuardrails(t)
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": "tmod:@turbot/turbot#/resource/types/turbot"},
		"turbot": map[string]interface{}{"id": lifecycleParentID, "akas": []interface{}{lifecycleParentAka}},
	})
	// The type Guardrails keeps every resource's type id on: a resource update reads its update schema.
	f.add(map[string]interface{}{
		"type":   map[string]interface{}{"uri": "tmod:@turbot/turbot#/resource/types/resourceType"},
		"turbot": map[string]interface{}{"id": lifecycleTypeObjectID},
	})
	if c.fixtures != nil {
		c.fixtures(f)
	}
	return f
}

const (
	lifecycleParentID  = "100"
	lifecycleParentAka = "tmod:@turbot/turbot#/"
	// lifecycleTypeObjectID is the resource type the fake gives every resource it creates.
	lifecycleTypeObjectID = "9000"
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

// changedAttributes lists the attributes a diff would set, sorted.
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

func TestLifecycleWholeLife(t *testing.T) {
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
					if c.existing != "" {
						id = c.existing
					}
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

			// Update: each argument that can change in place, one after the other. Every step sends the one update
			// mutation and no other write.
			if c.update != "" {
				args := c.config
				for i, change := range c.changes {
					i, change := i, change
					args = with(args, change)
					steps = append(steps, resource.TestStep{
						Config:             c.hcl(args),
						ExpectNonEmptyPlan: change.notSent && !change.settles,
						PreConfig:          f.forget,
						Check: func(*terraform.State) error {
							want := []string{c.update}
							if change.also != "" {
								want = []string{change.also, c.update}
							}
							if got := f.ops(); strings.Join(got, ",") != strings.Join(want, ",") {
								return fmt.Errorf("changing %s sent %v, want %v", change.arg, got, want)
							}
							if change.also != "" && !jsonEqual(f.input(change.also), withID(change.alsoInput, id)) {
								return fmt.Errorf("changing %s: %s sent\n%s\nwant\n%s", change.arg, change.also,
									prettyJSON(f.input(change.also)), prettyJSON(withID(change.alsoInput, id)))
							}
							input := f.input(c.update)
							if !c.updateHasNoID && input["id"] != id {
								return fmt.Errorf("%s was sent for %v, want %s", c.update, input["id"], id)
							}
							if got, sentIt := fakeLookupOK(input, change.sent); !change.notSent && (!sentIt || !jsonEqual(got, change.want)) {
								return fmt.Errorf("changing %s: %s sent %s = %s (sent at all: %v), want %s", change.arg, c.update, change.sent,
									prettyJSON(got), sentIt, prettyJSON(change.want))
							}
							// With every change in place, the update carries the whole of what the resource sends.
							wantInput := withID(c.updateInput, id)
							if c.updateHasNoID {
								wantInput = c.updateInput
							}
							if i == len(c.changes)-1 && !jsonEqual(input, wantInput) {
								return fmt.Errorf("the last update sent\n%s\nwant\n%s", prettyJSON(input), prettyJSON(wantInput))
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
					if input == nil {
						// deleteSmartFolder(input: {id: $id}) names the object in a variable of its own.
						input = calls[0].Variables
					}
					if input[key] != id || len(input) != 1 {
						return fmt.Errorf("%s sent %v, want {%s: %s}", c.delete, input, key, id)
					}
					if !c.keepsObject && f.has(id) {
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

// created applies the case's configuration and returns the state, with the fake ready for the next call.
func (c lifecycleCase) created(t *testing.T) (*fakeGuardrails, *lifecycleDriver, *terraform.InstanceState) {
	t.Helper()
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(c.config)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	if state == nil || state.ID == "" {
		t.Fatalf("create left no id in state: %v", state)
	}
	f.forget()
	return f, d, state
}

// Changing any argument of a grant or a grant activation plans a replacement, and a resource that has an update plans
// none for the arguments that can change in place.
func TestLifecycleReplacement(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			_, d, state := c.created(t)

			if c.update == "" {
				// Every argument forces a new resource: the configuration holds only arguments the replace list names.
				for arg := range c.config {
					if _, ok := c.replace[arg]; !ok {
						t.Errorf("%s has no update, so a change to %s must replace it, and the case names no new value for it", c.resource, arg)
					}
				}
			}
			args := make([]string, 0, len(c.replace))
			for arg := range c.replace {
				args = append(args, arg)
			}
			sort.Strings(args)
			for _, arg := range args {
				diff := d.plan(state, with(c.config, lifecycleChange{arg: arg, value: c.replace[arg]}))
				if diff == nil || !diff.RequiresNew() {
					t.Errorf("changing %s must plan a replacement, the plan is %v", arg, changedAttributes(diff))
				}
			}
			for _, change := range c.changes {
				diff := d.plan(state, with(c.config, change))
				if diff != nil && diff.RequiresNew() {
					t.Errorf("changing %s must update in place, but the plan replaces the resource", change.arg)
				}
			}
			if diff := d.plan(state, c.config); !diff.Empty() {
				t.Errorf("planning the configuration that made the resource must show no change, got %v", changedAttributes(diff))
			}
		})
	}
}

// planError is the error planning a configuration gives, or nil when it plans.
func (d *lifecycleDriver) planError(state *terraform.InstanceState, args map[string]interface{}) error {
	d.t.Helper()
	_, err := d.p.Diff(d.info, state, terraform.NewResourceConfigRaw(args))
	return err
}

// An argument Guardrails cannot update is refused at plan time, by name, with the old and the new value, and the plan
// replaces nothing. The same value on a resource that does not exist yet plans a create, and the plan of the
// configuration that made the resource is not refused.
func TestLifecycleRefusesWhatGuardrailsCannotUpdate(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if len(c.refused) == 0 {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			f, d, state := c.created(t)
			args := make([]string, 0, len(c.refused))
			for arg := range c.refused {
				args = append(args, arg)
			}
			sort.Strings(args)
			for _, arg := range args {
				changed := with(c.config, lifecycleChange{arg: arg, value: c.refused[arg]})

				err := d.planError(state, changed)

				if err == nil {
					t.Errorf("changing %s must be refused at plan time, and it planned", arg)
					continue
				}
				for _, want := range []string{arg + " cannot be changed", fmt.Sprintf("%q", state.Attributes[arg]), fmt.Sprintf("%q", c.refused[arg])} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal of %s is %q, which lacks %s", arg, err, want)
					}
				}
				if !strings.Contains(err.Error(), "replacing it deletes it") {
					t.Errorf("the refusal of %s must say that nothing is replaced: %q", arg, err)
				}
				if diff := d.plan(nil, changed); diff.Empty() {
					t.Errorf("a new resource with %s changed must plan a create, got %v", arg, changedAttributes(diff))
				}
			}
			// Each refused argument is refused alone: the others, in place, still plan.
			if err := d.planError(state, c.config); err != nil {
				t.Errorf("planning the configuration that made the resource: %s", err)
			}
			for _, change := range c.changes {
				if err := d.planError(state, with(c.config, change)); err != nil {
					t.Errorf("changing %s must plan in place: %s", change.arg, err)
				}
			}
			if got := f.ops(); len(got) != 0 {
				t.Errorf("planning wrote %v", got)
			}
		})
	}
}

// After an import and a read, planning the configuration shows no change, apart from the arguments an import cannot
// bring back. Each of those is named in the case, and the plan names exactly them.
func TestLifecycleImportThenPlan(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			f, d, created := c.created(t)

			imported, err := d.p.ImportState(d.info, created.ID)
			if err != nil || len(imported) != 1 {
				t.Fatalf("import: %v, %v", imported, err)
			}
			state, err := d.refresh(imported[0])
			if err != nil || state == nil {
				t.Fatalf("read after import: %v, %v", state, err)
			}
			if state.ID != created.ID {
				t.Errorf("the import has id %q, want %q", state.ID, created.ID)
			}
			if got := f.ops(); len(got) != 0 {
				t.Errorf("an import and a read wrote %v", got)
			}

			for arg, want := range c.afterImport {
				if got := state.Attributes[arg]; got != want {
					t.Errorf("after an import and a read, %s is %q, want %q", arg, got, want)
				}
			}
			for _, arg := range c.notRead {
				if got := state.Attributes[arg]; got != "" {
					t.Errorf("%s is listed as one an import cannot bring back, but the state holds %q after it", arg, got)
				}
			}
			want := append([]string(nil), c.notRead...)
			sort.Strings(want)
			if got := plannedArguments(d.plan(state, c.config)); strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("planning after an import changes %v, want only the arguments an import cannot bring back: %v", got, want)
			}
		})
	}
}

// An object deleted outside Terraform is planned for creation again, and the refresh does not fail.
func TestLifecycleDeletedOutsideTerraform(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			f, d, state := c.created(t)
			f.remove(state.ID)

			refreshed, err := d.refresh(state)

			if err != nil {
				t.Fatalf("the refresh of an object deleted outside Terraform failed: %s", err)
			}
			if refreshed != nil {
				t.Fatalf("the refresh must drop the object from state, it kept id %q", refreshed.ID)
			}
			diff := d.plan(nil, c.config)
			if diff.Empty() {
				t.Fatalf("the plan after the object was deleted must create it again")
			}
			if got := f.ops(); len(got) != 0 {
				t.Errorf("a refresh wrote %v", got)
			}
		})
	}
}

// An error from the server on create, update or delete reaches the person with the server's words, and a failed
// delete leaves the resource in state. No secret appears in any of the messages.
func TestLifecycleServerErrors(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			const denied = "Forbidden: Insufficient permissions for resource 100"
			noSecret := func(op string, err error) {
				t.Helper()
				if err == nil {
					t.Fatalf("%s: the server's error did not reach the person", op)
				}
				if !strings.Contains(err.Error(), denied) {
					t.Errorf("%s: the error %q does not carry the server's message", op, err)
				}
				for arg, secret := range c.secrets {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("%s: the error names the value of %s: %s", op, arg, err)
					}
				}
			}

			t.Run("create", func(t *testing.T) {
				f := c.server(t)
				d := c.driver(t, f)
				f.failOn(c.create, denied)

				state, err := d.create(c.config)

				noSecret(c.create, err)
				if state != nil && state.ID != "" {
					t.Errorf("a failed create left id %q in state", state.ID)
				}
			})

			if c.update != "" {
				t.Run("update", func(t *testing.T) {
					f, d, state := c.created(t)
					f.failOn(c.update, denied)
					diff := d.plan(state, with(c.config, c.changes[0]))

					after, err := d.p.Apply(d.info, state, diff)

					noSecret(c.update, err)
					if f.object(state.ID) == nil {
						t.Errorf("a failed update lost the object")
					}
					if after == nil || after.ID == "" {
						t.Errorf("a failed update dropped the resource from state, though the object is still on the server")
					}
				})
			}

			t.Run("delete", func(t *testing.T) {
				f, d, state := c.created(t)
				f.failOn(c.delete, denied)

				after, err := d.destroy(state)

				noSecret(c.delete, err)
				if after == nil || after.ID != state.ID {
					t.Errorf("a failed delete must leave the resource in state, got %v", after)
				}
				if !f.has(state.ID) {
					t.Errorf("the failed delete removed the object")
				}

				// Once the server answers again, the delete goes through and the state is gone.
				f.healOp(c.delete)
				after, err = d.destroy(after)
				if err != nil {
					t.Fatalf("delete after the server recovered: %s", err)
				}
				if after != nil && after.ID != "" {
					t.Errorf("the delete left id %q in state", after.ID)
				}
				if !c.keepsObject && f.has(state.ID) {
					t.Errorf("the delete left the object on the server")
				}
			})

			t.Run("read", func(t *testing.T) {
				f, d, state := c.created(t)
				read := map[bool]string{true: "activeGrant", false: "resource"}[c.resource == "turbot_grant_activation"]
				if c.resource == "turbot_grant" {
					read = "grant"
				}
				if c.read != "" {
					read = c.read
				}
				f.failOn(read, denied)

				refreshed, err := d.refresh(state)

				noSecret("read", err)
				if refreshed == nil || refreshed.ID == "" {
					t.Errorf("a failed read must not drop the resource from state")
				}
			})
		})
	}
}

// A sensitive argument keeps its configured value in state after a read, because Guardrails never returns it.
func TestLifecycleSecretsStayInState(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if len(c.secrets) == 0 {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			_, d, state := c.created(t)

			for arg, secret := range c.secrets {
				if got := state.Attributes[arg]; got != secret {
					t.Errorf("after the create, %s in state is %q, want the configured value", arg, got)
				}
			}
			for round := 1; round <= 2; round++ {
				var err error
				if state, err = d.refresh(state); err != nil {
					t.Fatalf("read %d: %s", round, err)
				}
				for arg, secret := range c.secrets {
					if got := state.Attributes[arg]; got != secret {
						t.Errorf("after read %d, %s in state is %q, want the configured value", round, arg, got)
					}
				}
			}
			for arg := range c.secrets {
				if !c.schema()[arg].Sensitive {
					t.Errorf("%s holds a secret and must be Sensitive", arg)
				}
			}
		})
	}
}

func (c lifecycleCase) schema() map[string]*schema.Schema {
	return Provider().(*schema.Provider).ResourcesMap[c.resource].Schema
}

// Every argument of each resource is configured by the case, changed by it, replaced by it, or skipped with a reason:
// an argument added to a resource without a test fails here and is named.
func TestLifecycleCasesCoverEveryArgument(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			named := map[string]bool{}
			for arg := range c.config {
				named[arg] = true
			}
			for _, change := range c.changes {
				named[change.arg] = true
			}
			for arg := range c.replace {
				named[arg] = true
			}
			for arg := range c.refused {
				named[arg] = true
			}
			for arg, reason := range c.skip {
				if reason == "" {
					t.Errorf("%s is skipped with no reason", arg)
				}
				if named[arg] {
					t.Errorf("%s is skipped and also tested", arg)
				}
				named[arg] = true
			}
			for arg, s := range c.schema() {
				if s.Computed && !s.Optional {
					continue // set by Guardrails, never by the configuration
				}
				if !named[arg] {
					t.Errorf("no lifecycle test sets %s: configure it, change it, replace it, or skip it with a reason", arg)
				}
			}
			for arg := range named {
				if _, ok := c.schema()[arg]; !ok {
					t.Errorf("%s is not an argument of %s", arg, c.resource)
				}
			}
			for _, arg := range c.notRead {
				if _, ok := c.schema()[arg]; !ok {
					t.Errorf("%s is not an argument of %s", arg, c.resource)
				}
			}
		})
	}
}
