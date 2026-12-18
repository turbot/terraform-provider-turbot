package turbot

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/terraform"
)

// What an update does with an argument removed from the configuration (#325). Guardrails keeps what an update leaves
// out, so a removal is either sent as the empty value Guardrails takes (removals and the tags, below) or refused at plan
// time where Guardrails ignores an empty value (unremovable). The fake server (fake_guardrails_test.go) keeps what it
// is told to, merges tags where Guardrails does and ignores an empty value where Guardrails does, so a removal that is
// not sent, or sent as the wrong empty value, leaves the plan with a change and the test fails.

// withoutAll is the arguments with these removed.
func withoutAll(args map[string]interface{}, removed ...string) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range args {
		out[k] = v
	}
	for _, arg := range removed {
		delete(out, arg)
	}
	return out
}

// Removing an argument Guardrails clears sends the empty value, and the next plan shows no change.
func TestLifecycleRemovalIsSent(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		for _, removal := range c.removals {
			removal := removal
			t.Run(c.resource+"/"+removal.arg, func(t *testing.T) {
				f, d, state := c.created(t)
				args := without(c.config, removal.arg)

				state = d.update(state, args)

				if got := f.ops(); len(got) != 1 || got[0] != c.update {
					t.Fatalf("removing %s sent %v, want [%s]", removal.arg, got, c.update)
				}
				got, sentIt := fakeLookupOK(f.input(c.update), removal.sent)
				if !sentIt || !jsonEqual(got, removal.want) {
					t.Errorf("removing %s: %s sent %s = %s (sent at all: %v), want %s", removal.arg, c.update, removal.sent,
						prettyJSON(got), sentIt, prettyJSON(removal.want))
				}
				d.requireSettled(state, args)
			})
		}
	}
}

// Removing one of several tags removes only that tag, and removing the last one removes it: each reaches Guardrails and
// the next plan shows no change. A directory, a folder, a resource, a file and a typed filter merge the tags they are
// sent and take a null for a dropped one; a policy pack replaces them, so the last one is removed by sending an empty map.
func TestLifecycleRemovedTagsAreSent(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if _, ok := c.config["tags"]; !ok || c.update == "" {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			merges := fakeMergesTags[c.update] || c.update == "updateTypedFilter"
			two := map[string]interface{}{"team": "a", "env": "b"}
			f, d, state := c.createdWith(t, with(c.config, lifecycleChange{arg: "tags", value: two}))
			id := state.ID
			tagsOnServer := func() map[string]interface{} {
				meta, _ := f.object(id)["turbot"].(map[string]interface{})
				tags, _ := meta["tags"].(map[string]interface{})
				return tags
			}

			// One of two.
			one := map[string]interface{}{"team": "a"}
			args := with(c.config, lifecycleChange{arg: "tags", value: one})
			state = d.update(state, args)
			want := one
			if merges {
				want = map[string]interface{}{"team": "a", "env": nil}
			}
			if got := f.input(c.update)["tags"]; !jsonEqual(got, want) {
				t.Errorf("removing one of two tags: %s sent tags %s, want %s", c.update, prettyJSON(got), prettyJSON(want))
			}
			if got := tagsOnServer(); !jsonEqual(got, one) {
				t.Errorf("removing one of two tags left %s in Guardrails, want only team", prettyJSON(got))
			}
			state = d.requireSettled(state, args)

			// The last one.
			f.forget()
			args = without(c.config, "tags")
			state = d.update(state, args)
			want = map[string]interface{}{}
			if merges {
				want = map[string]interface{}{"team": nil}
			}
			if got, sentIt := fakeLookupOK(f.input(c.update), "tags"); !sentIt || !jsonEqual(got, want) {
				t.Errorf("removing the last tag: %s sent tags %s (sent at all: %v), want %s", c.update, prettyJSON(got), sentIt, prettyJSON(want))
			}
			if got := tagsOnServer(); len(got) != 0 {
				t.Errorf("removing the last tag left %s in Guardrails", prettyJSON(got))
			}
			d.requireSettled(state, args)
		})
	}
}

// createdWith is created with another configuration.
func (c lifecycleCase) createdWith(t *testing.T, args map[string]interface{}) (*fakeGuardrails, *lifecycleDriver, *terraform.InstanceState) {
	t.Helper()
	f := c.server(t)
	d := c.driver(t, f)
	state, err := d.create(args)
	if err != nil {
		t.Fatalf("create: %s", err)
	}
	f.forget()
	return f, d, state
}

// Removing an argument Guardrails ignores an empty value for is an error at plan time that names it and says what to do,
// and nothing is sent. A configuration that never set it, and one that sets another value, plan as before.
func TestLifecycleRefusesRemovalOfWhatGuardrailsKeeps(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if len(c.unremovable) == 0 {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			f, d, state := c.created(t)
			for _, arg := range c.unremovable {
				if _, ok := c.config[arg]; !ok {
					t.Fatalf("the case lists %s as unremovable and does not configure it", arg)
				}
				old := state.Attributes[arg]
				args := without(c.config, arg)

				err := d.planError(state, args)

				if err == nil {
					t.Errorf("removing %s must be refused at plan time, and it planned", arg)
					continue
				}
				for _, want := range []string{arg + " cannot be removed", fmt.Sprintf("%q", old), "Set a new value"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the refusal of removing %s is %q, which lacks %s", arg, err, want)
					}
				}
				// Removing nothing else is refused, and a new value is sent.
				if err := d.planError(state, with(c.config, lifecycleChange{arg: arg, value: fmt.Sprint(c.config[arg]) + "-2"})); err != nil {
					t.Errorf("changing %s to another value must plan: %s", arg, err)
				}
				// A new resource has nothing to remove.
				if diff := d.plan(nil, args); diff.Empty() {
					t.Errorf("a new resource without %s must plan a create", arg)
				}
			}
			if got := f.ops(); len(got) != 0 {
				t.Errorf("planning wrote %v", got)
			}
		})
	}
}

// A plan that replaces the resource creates it again without the argument, so removing one in the same plan is not
// refused. Each argument that replaces a resource with unremovable arguments is named by the case.
func TestLifecycleRemovalWhileReplacingIsNotRefused(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if len(c.unremovable) == 0 || len(c.replace) == 0 {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			_, d, state := c.created(t)
			replaceArgs := make([]string, 0, len(c.replace))
			for arg := range c.replace {
				replaceArgs = append(replaceArgs, arg)
			}
			sort.Strings(replaceArgs)
			for _, replaceArg := range replaceArgs {
				for _, arg := range c.unremovable {
					args := without(with(c.config, lifecycleChange{arg: replaceArg, value: c.replace[replaceArg]}), arg)
					if err := d.planError(state, args); err != nil {
						t.Errorf("replacing the resource with %s changed and %s removed must plan: %s", replaceArg, arg, err)
					}
				}
			}
		})
	}
}

// A configuration that never set an argument Guardrails ignores an empty value for plans, applies and settles as before.
func TestLifecycleNeverSetArgumentsStillApply(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		if len(c.unremovable) == 0 {
			continue
		}
		t.Run(c.resource, func(t *testing.T) {
			args := withoutAll(c.config, c.unremovable...)
			_, d, state := c.createdWith(t, args)

			d.requireSettled(state, args)
			// An update of something else still goes through.
			changed := with(args, c.changes[0])
			if err := d.planError(state, changed); err != nil {
				t.Errorf("changing %s: %s", c.changes[0].arg, err)
			}
		})
	}
}

// The fake keeps what Guardrails keeps: an update that sends an empty value for an argument Guardrails ignores it for
// leaves the old value, and null clears a smart folder's filter. Without this the tests above would pass on a fake that
// clears everything.
func TestFakeKeepsWhatGuardrailsKeeps(t *testing.T) {
	var smart, local lifecycleCase
	for _, c := range lifecycleCases() {
		switch c.resource {
		case "turbot_smart_folder":
			smart = c
		case "turbot_local_directory_user":
			local = c
		}
	}
	for _, tc := range []struct {
		c    lifecycleCase
		sent map[string]interface{}
		arg  string // the argument that is kept
		want string
	}{
		{smart, map[string]interface{}{"description": ""}, "description", "d"},
		{local, map[string]interface{}{"data": map[string]interface{}{"givenName": nil}}, "given_name", "Kai"},
	} {
		tc := tc
		t.Run(tc.c.resource, func(t *testing.T) {
			f, d, state := tc.c.created(t)
			input := map[string]interface{}{"id": state.ID}
			for k, v := range tc.sent {
				input[k] = v
			}
			var err error
			if tc.c.resource == "turbot_smart_folder" {
				_, err = f.client().UpdateSmartFolder(input)
			} else {
				_, err = f.client().UpdateLocalDirectoryUserResource(input)
			}
			if err != nil {
				t.Fatalf("update: %s", err)
			}
			refreshed, err := d.refresh(state)
			if err != nil {
				t.Fatal(err)
			}
			if got := refreshed.Attributes[tc.arg]; got != tc.want {
				t.Errorf("%s is %q after an empty value was sent, want it kept as %q", tc.arg, got, tc.want)
			}
		})
	}

	t.Run("smart folder filter", func(t *testing.T) {
		f, d, state := smart.created(t)
		if _, err := f.client().UpdateSmartFolder(map[string]interface{}{"id": state.ID, "filter": nil}); err != nil {
			t.Fatal(err)
		}
		if _, err := d.refresh(state); err != nil {
			t.Fatal(err)
		}
		if filters := f.object(state.ID)["filters"]; filters != nil {
			t.Errorf("a null filter must clear it, the smart folder holds %v", filters)
		}
	})
}

// Every argument a case lists as removable or unremovable is an optional argument of the resource, and no argument is
// in both lists.
func TestLifecycleRemovalListsAreOptionalArguments(t *testing.T) {
	for _, c := range lifecycleCases() {
		c := c
		t.Run(c.resource, func(t *testing.T) {
			var args []string
			for _, r := range c.removals {
				args = append(args, r.arg)
			}
			args = append(args, c.unremovable...)
			sort.Strings(args)
			for i, arg := range args {
				s, ok := c.schema()[arg]
				if !ok || !s.Optional || s.Computed {
					t.Errorf("%s is not an optional, non-computed argument of %s", arg, c.resource)
				}
				if i > 0 && args[i-1] == arg {
					t.Errorf("%s is both removable and unremovable", arg)
				}
			}
		})
	}
}
