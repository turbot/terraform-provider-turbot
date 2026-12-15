package turbot

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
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

// resourcesWithOwnLifecycleTests are the resources whose lifecycle tests are their own, on a fake server of their own,
// rather than a case in lifecycleCases. Each names its test of a create, a read, an update, a delete and an import;
// TestOwnLifecycleTestsExist checks each is a test in this package.
var resourcesWithOwnLifecycleTests = map[string]map[string]string{
	"turbot_exemption": {
		"create": "TestExemptionLifecycle", "read": "TestExemptionReadsEveryPageOfGuardrails", "update": "TestExemptionLifecycle",
		"delete": "TestExemptionDeleteOfOneAlreadyGoneSucceeds", "import": "TestExemptionImport",
	},
	"turbot_notification_plan": {
		"create": "TestNotificationPlanCreateSendsOnlyWhatIsSet", "read": "TestNotificationPlanReadSetsState",
		"update": "TestNotificationPlanUpdateSendsOnlyWhatChanged", "delete": "TestNotificationPlanDeleteOfAPlanThatIsNotTheDefaultOnlyDeletes",
		"import": "TestNotificationPlanImport",
	},
	"turbot_notification_template": {
		"create": "TestNotificationTemplateCreateForEachOfTheSevenCases", "read": "TestNotificationTemplateReadSetsState",
		"update": "TestNotificationTemplateUpdateSendsOnlyWhatChanged", "delete": "TestNotificationTemplateDeleteOfOneThatIsNotTheDefaultOnlyDeletes",
		"import": "TestNotificationTemplateImport",
	},
}

// lifecycleTested is every resource that has lifecycle tests, by name.
func lifecycleTested() map[string]bool {
	tested := map[string]bool{}
	for _, c := range lifecycleCases() {
		tested[c.resource] = true
	}
	for name := range resourcesWithOwnLifecycleTests {
		tested[name] = true
	}
	return tested
}

// A resource counts as having its own lifecycle tests only when it names a test of each operation, and each test it
// names is a test in this package.
func TestOwnLifecycleTestsExist(t *testing.T) {
	tests := map[string]bool{}
	packages, err := parser.ParseDir(token.NewFileSet(), ".", func(info os.FileInfo) bool { return strings.HasSuffix(info.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
					tests[fn.Name.Name] = true
				}
			}
		}
	}
	for _, name := range sortedKeys(resourcesWithOwnLifecycleTests) {
		named := resourcesWithOwnLifecycleTests[name]
		for _, operation := range []string{"create", "read", "update", "delete", "import"} {
			switch test := named[operation]; {
			case test == "":
				t.Errorf("%s names no test of its %s", name, operation)
			case !tests[test]:
				t.Errorf("%s names %s as the test of its %s, and this package has no such test", name, test, operation)
			}
		}
		if _, ok := lifecycleCasesByName()[name]; ok {
			t.Errorf("%s has a case in lifecycleCases as well as tests of its own: keep one", name)
		}
	}
}

func lifecycleCasesByName() map[string]bool {
	byName := map[string]bool{}
	for _, c := range lifecycleCases() {
		byName[c.resource] = true
	}
	return byName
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
