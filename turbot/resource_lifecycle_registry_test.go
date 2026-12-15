package turbot

import (
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform/helper/schema"
)

// resourcesWithoutLifecycleTests are the registered resources that still have no offline lifecycle test of their own
// (create, read, update, delete and import against the fake Guardrails server). The list only shrinks.
//
// To take a resource off it, add the resource to lifecycleCases in identity_lifecycle_cases_test.go (or to its own
// table that TestEveryResourceHasLifecycleTestsOrIsListed counts), remove its name here, and lower the count below.
// Never add a name to this list: a new resource ships with its lifecycle tests.
var resourcesWithoutLifecycleTests = []string{
	"turbot_control_mute",
	"turbot_file",
	"turbot_folder",
	"turbot_guardrail",
	"turbot_mod",
	"turbot_policy_pack",
	"turbot_policy_pack_attachment",
	"turbot_policy_setting",
	"turbot_resource",
	"turbot_shadow_resource",
	"turbot_smart_folder",
	"turbot_smart_folder_attachment",
	"turbot_typed_filter",
	"turbot_watch",
}

// countOfResourcesWithoutLifecycleTests is how many names the list holds. It is a number so the list cannot grow by
// swapping one name for another: a change that adds one must raise this, and a review sees it.
const countOfResourcesWithoutLifecycleTests = 14

// resourcesWithOwnLifecycleTests have their create, read, update, delete and import tests in their own test file, not in
// lifecycleCases. Nothing checks that file for you: add a name here only when it has all five.
var resourcesWithOwnLifecycleTests = []string{
	"turbot_notification_plan",     // resource_turbot_notification_plan_test.go
	"turbot_notification_template", // resource_turbot_notification_template_test.go
	"turbot_exemption",             // resource_turbot_exemption_test.go
}

// lifecycleTested is every resource that has lifecycle tests, by name.
func lifecycleTested() map[string]bool {
	tested := map[string]bool{}
	for _, name := range resourcesWithOwnLifecycleTests {
		tested[name] = true
	}
	for _, c := range lifecycleCases() {
		tested[c.resource] = true
	}
	return tested
}

func TestEveryResourceHasLifecycleTestsOrIsListed(t *testing.T) {
	registered := Provider().(*schema.Provider).ResourcesMap
	tested := lifecycleTested()
	listed := map[string]bool{}
	for _, name := range resourcesWithoutLifecycleTests {
		if listed[name] {
			t.Errorf("%s is on resourcesWithoutLifecycleTests twice", name)
		}
		listed[name] = true
	}

	names := make([]string, 0, len(registered))
	for name := range registered {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		switch {
		case tested[name] && listed[name]:
			t.Errorf("%s has lifecycle tests now: take it off resourcesWithoutLifecycleTests and lower countOfResourcesWithoutLifecycleTests", name)
		case !tested[name] && !listed[name]:
			t.Errorf("%s is registered and has no lifecycle tests: add it to lifecycleCases (create, read, update, delete and import against the fake server). Do not add it to resourcesWithoutLifecycleTests, which only shrinks", name)
		}
	}
	for _, name := range resourcesWithoutLifecycleTests {
		if _, ok := registered[name]; !ok {
			t.Errorf("%s is on resourcesWithoutLifecycleTests and is not a registered resource: take it off", name)
		}
	}
	for name := range tested {
		if _, ok := registered[name]; !ok {
			t.Errorf("%s has a lifecycle case and is not a registered resource", name)
		}
	}
	if len(resourcesWithoutLifecycleTests) != countOfResourcesWithoutLifecycleTests {
		t.Errorf("resourcesWithoutLifecycleTests holds %d names and countOfResourcesWithoutLifecycleTests says %d: the list only shrinks, so lower the count when you take a name off, and never raise it",
			len(resourcesWithoutLifecycleTests), countOfResourcesWithoutLifecycleTests)
	}
}

// A case counts as the lifecycle tests of a resource only when it describes the whole life: what a create, a delete
// and (when the resource has one) an update send, and what the first apply configures.
func TestLifecycleCasesDescribeTheWholeLife(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range lifecycleCases() {
		if seen[c.resource] {
			t.Errorf("%s has two lifecycle cases", c.resource)
		}
		seen[c.resource] = true
		var missing []string
		for name, empty := range map[string]bool{
			"create": c.create == "", "delete": c.delete == "", "deleteKey": c.deleteKey == "", "config": len(c.config) == 0,
			"createInput": len(c.createInput) == 0,
		} {
			if empty {
				missing = append(missing, name)
			}
		}
		if c.update != "" && (len(c.changes) == 0 || len(c.updateInput) == 0) {
			missing = append(missing, "changes and updateInput of its update")
		}
		if c.update == "" && len(c.replace) == 0 {
			missing = append(missing, "replace: a resource with no update replaces on every change")
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			t.Errorf("the case for %s does not describe it: %s", c.resource, strings.Join(missing, ", "))
		}
	}
}
