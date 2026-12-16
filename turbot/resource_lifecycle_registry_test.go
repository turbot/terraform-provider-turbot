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

// resourcesWithoutLifecycleTests are the registered resources that have no offline lifecycle test of their own (create,
// read, update, delete and import against the fake Guardrails server). It is empty, and the check below keeps it so:
// a new resource ships with its lifecycle tests, in lifecycleCases (platform_lifecycle_cases_test.go and
// identity_lifecycle_cases_test.go) or, when its life is not a create, an update and a delete of one object, in tests of
// its own named in lifecycleTestsOutsideTheTable.
//
// Never add a name here. A name is listed only to say that a resource has no tests yet, and the count below must go up
// with it, which a review sees.
var resourcesWithoutLifecycleTests = []string{}

// countOfResourcesWithoutLifecycleTests is how many names the list holds. It is a number so the list cannot grow by
// swapping one name for another: a change that adds one must raise this, and a review sees it.
const countOfResourcesWithoutLifecycleTests = 0

// lifecycleTests names, for a resource whose lifecycle tests are not a case of the table, the test that covers each part
// of its life. A part a resource has no such operation for (an attachment has no update) is empty and names the test
// of what happens instead.
type lifecycleTests struct {
	create, read, update, delete, imported string
	// deletedOutside is the test of an object gone from the server, errors the test of a refusal by the server.
	deletedOutside, errors string
}

func (l lifecycleTests) names() []string {
	return []string{l.create, l.read, l.update, l.delete, l.imported, l.deletedOutside, l.errors}
}

// lifecycleTestsOutsideTheTable is every resource whose lifecycle tests are not a case of the table. A test named here
// must exist in this package: the check below reads the test files.
func lifecycleTestsOutsideTheTable() map[string]lifecycleTests {
	byName := map[string]lifecycleTests{}
	// The two attachments, which the tests run through one after the other, both by name.
	attachment := lifecycleTests{
		create: "TestAttachmentLifecycle", read: "TestAttachmentLifecycle", update: "TestAttachmentChangeReplaces",
		delete: "TestAttachmentLifecycle", imported: "TestAttachmentChangeReplaces",
		deletedOutside: "TestAttachmentDeletedOutsideTerraform", errors: "TestAttachmentServerErrors",
	}
	for _, a := range attachmentCases {
		byName[a.resource] = attachment
	}
	byName["turbot_shadow_resource"] = lifecycleTests{
		create: "TestShadowResourceLifecycle", read: "TestShadowResourceLifecycle", update: "TestShadowResourceChangeReplaces",
		delete: "TestShadowResourceLifecycle", imported: "TestShadowResourceImport",
		deletedOutside: "TestShadowResourceDeletedOutsideTerraform", errors: "TestShadowResourceWaitsAndRetries",
	}
	// The guardrail and the two notification resources were added with offline tests of their own, against a server
	// scripted in the test (resource_turbot_guardrail*_test.go, notification_fake_server_test.go).
	byName["turbot_guardrail"] = lifecycleTests{
		create: "TestGuardrailCreateSendsResourceTypes", read: "TestGuardrailReadSetsResourceTypes",
		update: "TestGuardrailUpdateSendsTheChosenTypes", delete: "TestGuardrailDeleteWithResourceTypesUsesItsOwnMutation",
		imported: "TestGuardrailImportThenPlanShowsNoChange", deletedOutside: "TestGuardrailReadDropsStateWhenGone",
		errors: "TestGuardrailReadKeepsStateOnOtherError",
	}
	byName["turbot_notification_plan"] = lifecycleTests{
		create: "TestNotificationPlanCreateSendsOnlyWhatIsSet", read: "TestNotificationPlanReadSetsState",
		update: "TestNotificationPlanUpdateSendsOnlyWhatChanged", delete: "TestNotificationPlanDeleteOfAPlanThatIsNotTheDefaultOnlyDeletes",
		imported: "TestNotificationPlanImport", deletedOutside: "TestNotificationPlanReadGoneRemovesItFromState",
		errors: "TestNotificationPlanDeleteRefusedWhileInUseSaysSoInTheServersWords",
	}
	byName["turbot_notification_template"] = lifecycleTests{
		create: "TestNotificationTemplateCreateForEachOfTheSevenCases", read: "TestNotificationTemplateReadSetsState",
		update: "TestNotificationTemplateUpdateSendsOnlyWhatChanged", delete: "TestNotificationTemplateDeleteOfOneThatIsNotTheDefaultOnlyDeletes",
		imported: "TestNotificationTemplateImport", deletedOutside: "TestNotificationTemplateReadGoneRemovesItFromState",
		errors: "TestNotificationTemplateDeleteOfAShippedTemplateIsRefusedInTheServersWords",
	}
	byName["turbot_exemption"] = lifecycleTests{
		create: "TestExemptionLifecycle", read: "TestExemptionLifecycle", update: "TestExemptionLifecycle",
		delete: "TestExemptionLifecycle", imported: "TestExemptionImport",
		deletedOutside: "TestExemptionReadGoneRemovesItFromState",
		errors:         "TestExemptionDeleteRefusedSaysSoInTheServersWords",
	}
	return byName
}

// lifecycleTested is every resource that has lifecycle tests, by name.
func lifecycleTested() map[string]bool {
	tested := map[string]bool{}
	for _, c := range lifecycleCases() {
		tested[c.resource] = true
	}
	for name := range lifecycleTestsOutsideTheTable() {
		tested[name] = true
	}
	return tested
}

// testFunctions is the name of every test function of this package.
func testFunctions(t *testing.T) map[string]bool {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package: %s", err)
	}
	found := map[string]bool{}
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file.Name(), nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %s", file.Name(), err)
		}
		for _, declaration := range parsed.Decls {
			if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				found[fn.Name.Name] = true
			}
		}
	}
	return found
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

// A resource counted by tests of its own names a test for each part of its life, and each named test exists.
func TestLifecycleTestsOutsideTheTableExist(t *testing.T) {
	functions := testFunctions(t)
	inTable := map[string]bool{}
	for _, c := range lifecycleCases() {
		inTable[c.resource] = true
	}
	for resource, tests := range lifecycleTestsOutsideTheTable() {
		if inTable[resource] {
			t.Errorf("%s is a case of the table and also names tests of its own", resource)
		}
		for _, name := range tests.names() {
			switch {
			case name == "":
				t.Errorf("%s names no test for a part of its life", resource)
			case !functions[name]:
				t.Errorf("%s names %s, which is not a test of this package", resource, name)
			}
		}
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
