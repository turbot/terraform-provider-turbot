package apiClient

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/turbot/terraform-provider-turbot/apiClient/schemacheck"
)

// Every GraphQL document the provider can send is built by a function in this package, and every one of those
// functions is listed below with the documents it builds. TestEveryDocumentIsComparedWithTheSchema compares each with
// the schema in testdata/provider.graphql, and TestEveryDocumentBuilderIsListed fails for a function that builds a
// document and is not listed, so a query or mutation added without a check fails the unit tests.
//
// A function with an argument builds more than one document: list each shape it can build. The lifecycle tests in
// the turbot package compare the variables sent with each document, through the fake servers, as the resources send
// them. Here each document is sent with the smallest variables its operation takes.

func one(builder func() string) func() []string {
	return func() []string { return []string{builder()} }
}

func withProperties(builder func([]interface{}) string, properties []interface{}) func() []string {
	return func() []string { return []string{builder(properties), builder(nil)} }
}

var documentBuilders = map[string]func() []string{
	"activateGrantMutation":                   one(activateGrantMutation),
	"createExemptionMutation":                 one(createExemptionMutation),
	"createGoogleDirectoryMutation":           withProperties(createGoogleDirectoryMutation, googleDirectoryProperties),
	"createGrantMutation":                     one(createGrantMutation),
	"createExemptionMutation":                 one(createExemptionMutation),
	"createGroupProfileMutation":              withProperties(createGroupProfileMutation, groupProfileProperties),
	"createGuardrailMutation":                 one(createGuardrailMutation),
	"createLdapDirectoryMutation":             withProperties(createLdapDirectoryMutation, ldapDirectoryProperties),
	"createLocalDirectoryMutation":            withProperties(createLocalDirectoryMutation, localDirectoryProperties),
	"createNotificationPlanMutation":          one(createNotificationPlanMutation),
	"createNotificationTemplateMutation":      one(createNotificationTemplateMutation),
	"createPolicySettingMutation":             one(createPolicySettingMutation),
	"createProfileMutation":                   withProperties(createProfileMutation, profileProperties),
	"createResourceMutation":                  withProperties(createResourceMutation, folderProperties),
	"createSamlDirectoryMutation":             withProperties(createSamlDirectoryMutation, samlDirectoryProperties),
	"createSmartFolderAttachmentMutation":     one(createSmartFolderAttachmentMutation),
	"createSmartFolderMutation":               one(createSmartFolderMutation),
	"createTurbotDirectoryMutation":           withProperties(createTurbotDirectoryMutation, turbotDirectoryProperties),
	"createTypedFilterMutation":               one(createTypedFilterMutation),
	"createWatchMutation":                     one(createWatchMutation),
	"deactivateGrantMutation":                 one(deactivateGrantMutation),
	"deleteExemptionMutation":                 one(deleteExemptionMutation),
	"deleteGoogleDirectoryMutation":           one(deleteGoogleDirectoryMutation),
	"deleteGrantMutation":                     one(deleteGrantMutation),
	"deleteGroupProfileMutation":              one(deleteGroupProfileMutation),
	"deleteGuardrailMutation":                 one(deleteGuardrailMutation),
	"deleteLdapDirectory":                     one(deleteLdapDirectory),
	"deleteLocalDirectoryMutation":            one(deleteLocalDirectoryMutation),
	"deleteNotificationPlanMutation":          one(deleteNotificationPlanMutation),
	"deleteNotificationTemplateMutation":      one(deleteNotificationTemplateMutation),
	"deletePolicySettingMutation":             one(deletePolicySettingMutation),
	"deleteProfileMutation":                   one(deleteProfileMutation),
	"deleteResourceMutation":                  one(deleteResourceMutation),
	"deleteSamlDirectoryMutation":             one(deleteSamlDirectoryMutation),
	"deleteSmartFolderMutation":               one(deleteSmartFolderMutation),
	"deleteTurbotDirectoryMutation":           one(deleteTurbotDirectoryMutation),
	"deleteTypedFilterMutation":               one(deleteTypedFilterMutation),
	"deleteWatchMutation":                     one(deleteWatchMutation),
	"detachSmartFolderAttachment":             one(detachSmartFolderAttachment),
	"featureFlagQuery":                        one(featureFlagQuery),
	"findPolicySettingQuery":                  one(findPolicySettingQuery),
	"findPolicySettingWithoutSecretsQuery":    one(findPolicySettingWithoutSecretsQuery),
	"findPolicyTypeQuery":                     one(findPolicyTypeQuery),
	"getResourceTypeIdQuery":                  one(getResourceTypeIdQuery),
	"inputFieldsQuery":                        one(inputFieldsQuery),
	"installModMutation":                      one(installModMutation),
	"listNotificationPlansQuery":              one(listNotificationPlansQuery),
	"listNotificationTemplatesQuery":          one(listNotificationTemplatesQuery),
	"makeNotificationPlanDefaultMutation":     one(makeNotificationPlanDefaultMutation),
	"makeNotificationTemplateDefaultMutation": one(makeNotificationTemplateDefaultMutation),
	"modVersionsQuery":                        one(modVersionsQuery),
	"muteControlMutation":                     one(muteControlMutation),
	"putResourceMutation":                     withProperties(putResourceMutation, folderProperties),
	"readActiveGrantQuery":                    one(readActiveGrantQuery),
	"readAttachedPolicyPacksQuery":            one(readAttachedPolicyPacksQuery),
	"readControlQuery": func() []string {
		return []string{
			readControlQuery(ControlIdArgument("300500")),
			// the turbot_control data source reads a control by its type and its resource
			readControlQuery(ControlTypeArgument("tmod:@turbot/turbot#/control/types/controlInstalled", "178806515411691")),
		}
	},
	"readExemptionQuery":                   one(readExemptionQuery),
	"readFullResourceQuery":                one(readFullResourceQuery),
	"readGoogleDirectoryQuery":             one(readGoogleDirectoryQuery),
	"readGrantQuery":                       one(readGrantQuery),
	"readGuardrailQuery":                   func() []string { return []string{readGuardrailQuery(false), readGuardrailQuery(true)} },
	"readGuardrailTypeQuery":               one(readGuardrailTypeQuery),
	"readModQuery":                         one(readModQuery),
	"readNotificationPlanQuery":            one(readNotificationPlanQuery),
	"readNotificationTemplateQuery":        one(readNotificationTemplateQuery),
	"readPolicyPackIdentityQuery":          one(readPolicyPackIdentityQuery),
	"readPolicySettingQuery":               one(readPolicySettingQuery),
	"readPolicySettingWithoutSecretsQuery": one(readPolicySettingWithoutSecretsQuery),
	"readPolicyValueQuery":                 one(readPolicyValueQuery),
	"readResourceListQuery": func() []string {
		return []string{readResourceListQuery(nil), readResourceListQuery(map[string]string{"title": "title", "parent": "turbot.parentId"})}
	},
	"readResourceQuery":                  withProperties(readResourceQuery, folderProperties),
	"readSmartFolderQuery":               one(readSmartFolderQuery),
	"readTypedFilterQuery":               one(readTypedFilterQuery),
	"readWatchQuery":                     one(readWatchQuery),
	"uninstallModMutation":               one(uninstallModMutation),
	"unMuteControlMutation":              one(unMuteControlMutation),
	"updateExemptionMutation":            one(updateExemptionMutation),
	"updateGoogleDirectoryMutation":      withProperties(updateGoogleDirectoryMutation, googleDirectoryProperties),
	"updateGroupProfileMutation":         withProperties(updateGroupProfileMutation, groupProfileProperties),
	"updateGuardrailMutation":            one(updateGuardrailMutation),
	"updateLdapDirectoryMutation":        withProperties(updateLdapDirectoryMutation, ldapDirectoryProperties),
	"updateLocalDirectoryMutation":       withProperties(updateLocalDirectoryMutation, localDirectoryProperties),
	"updateNotificationPlanMutation":     one(updateNotificationPlanMutation),
	"updateNotificationTemplateMutation": one(updateNotificationTemplateMutation),
	"updatePolicySettingMutation":        one(updatePolicySettingMutation),
	"updateProfileMutation":              withProperties(updateProfileMutation, profileProperties),
	"updateResourceMutation":             withProperties(updateResourceMutation, folderProperties),
	"updateSamlDirectoryMutation":        withProperties(updateSamlDirectoryMutation, samlDirectoryProperties),
	"updateSmartFolderMutation":          one(updateSmartFolderMutation),
	"updateTurbotDirectoryMutation":      withProperties(updateTurbotDirectoryMutation, turbotDirectoryProperties),
	"updateTypedFilterMutation":          one(updateTypedFilterMutation),
	"updateWatchMutation":                one(updateWatchMutation),
	"validationQuery":                    func() []string { query, _ := validationQuery(); return []string{query} },
}

// documentLike is a string that is a GraphQL document: a query, a mutation or a subscription (query Name(...) {,
// mutation {, query($id: ID!) {), a fragment, or a query written as { field ... }. A string that only starts with the
// word, such as "query failed", is not one, and neither is JSON.
var documentLike = regexp.MustCompile(`^((query|mutation|subscription)(\s+\w+)?\s*[({]|fragment\s+\w+\s+on\s|\{\s*[A-Za-z_])`)

// documentBuilderNames is the name of each function, constant or variable in the source that holds a GraphQL
// document in a string.
func documentBuilderNames(t *testing.T, filename string, source interface{}) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filename, source, 0)
	if !assert.NoError(t, err) {
		return nil
	}
	var names []string
	// holds is whether a declaration or a spec of a grouped const or var has a string that is a document in it.
	holds := func(node ast.Node) bool {
		found := false
		ast.Inspect(node, func(inner ast.Node) bool {
			if literal, ok := inner.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				text, err := strconv.Unquote(literal.Value)
				if err == nil && documentLike.MatchString(strings.TrimSpace(text)) {
					found = true
				}
			}
			return true
		})
		return found
	}
	for _, declaration := range file.Decls {
		switch d := declaration.(type) {
		case *ast.FuncDecl:
			if holds(d) {
				names = append(names, d.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if value, ok := spec.(*ast.ValueSpec); ok && len(value.Names) > 0 && holds(value) {
					names = append(names, value.Names[0].Name)
				}
			}
		}
	}
	return names
}

// unlisted is what is in found and not in listed, sorted.
func unlisted(found []string, listed map[string]func() []string) []string {
	var missing []string
	for _, name := range found {
		if _, ok := listed[name]; !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

func TestEveryDocumentIsComparedWithTheSchema(t *testing.T) {
	for name, builder := range documentBuilders {
		documents := builder()
		assert.NotEmpty(t, documents, name)
		for _, document := range documents {
			variables, err := schemacheck.MinimalVariables(document)
			if !assert.NoError(t, err, "%s builds a document the schema refuses", name) {
				continue
			}
			assert.NoError(t, schemacheck.Check(document, variables), "%s builds a document the schema refuses", name)
		}
	}
}

func TestEveryDocumentBuilderIsListed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	assert.NoError(t, err)
	found := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		assert.NoError(t, err)
		for _, name := range documentBuilderNames(t, file, source) {
			found[name] = true
		}
	}
	var names []string
	for name := range found {
		names = append(names, name)
	}
	assert.Empty(t, unlisted(names, documentBuilders),
		"these functions build a GraphQL document and are not in documentBuilders: add each, so the schema checks what it sends")

	// A name listed here that no function has any more is a check of nothing.
	for name := range documentBuilders {
		assert.True(t, found[name], "%s is in documentBuilders and builds no document: remove it", name)
	}
}

// The test above is only worth anything if it finds a query or a mutation that was added later, however it is written:
// these are documents, unlisted, and these are strings that are not.
func TestADocumentBuilderAddedLaterIsFound(t *testing.T) {
	source := "package apiClient\n" +
		"func readThingQuery() string { return `query ReadThing($id: ID!) { thing(id: $id) { id } }` }\n" +
		"func deleteThingMutation() string { return \"mutation DeleteThing($id: ID!) { deleteThing(id: $id) { id } }\" }\n" +
		"func rawQuery() string { return `{\n  thing { id }\n}` }\n" +
		"func oneLineQuery() string { return `{ thing { id } }` }\n" +
		"func anonymousQuery() string { return `query($id: ID!) { thing(id: $id) { id } }` }\n" +
		"func tightMutation() string { return `mutation{ makeThing { id } }` }\n" +
		"const constantQuery = `query ReadOther { other { id } }`\n" +
		"const (\n  groupedFirst = `query First { first { id } }`\n  groupedPlain = \"plain\"\n  groupedSecond = `query Second { second { id } }`\n)\n" +
		"var variableQuery = \"query ReadMore {\" + \"more { id } }\"\n" +
		"func thingFragment() string { return `thing {\n id\n}` }\n" +
		"func failure() error { return errors.New(\"query failed\") }\n" +
		"func response() string { return `{\"data\":{\"thing\":null}}` }\n"
	found := documentBuilderNames(t, "added.go", source)

	assert.ElementsMatch(t, []string{"readThingQuery", "deleteThingMutation", "rawQuery", "oneLineQuery", "anonymousQuery",
		"tightMutation", "constantQuery", "groupedFirst", "groupedSecond", "variableQuery"}, found)
	assert.Equal(t, []string{"anonymousQuery", "constantQuery", "deleteThingMutation", "groupedFirst", "groupedSecond", "oneLineQuery", "rawQuery", "readThingQuery",
		"tightMutation", "variableQuery"}, unlisted(found, documentBuilders))
	assert.Empty(t, unlisted([]string{"createTypedFilterMutation"}, documentBuilders))
}

// A document the schema refuses fails the check, whichever builder made it.
func TestADocumentWithAMisspelledFieldFailsTheCheck(t *testing.T) {
	document := strings.Replace(createTypedFilterMutation(), "title", "titel", 1)
	variables, err := schemacheck.MinimalVariables(document)
	assert.Error(t, err, "the document is refused before any variables are made for it")
	assert.Nil(t, variables)
	assert.Contains(t, schemacheck.Check(document, map[string]interface{}{}).Error(), `Cannot query field "titel"`)
}

// The exemption documents are checked against the schema like every other: an input field it does not take, and an
// effect it has no value for, are refused.
func TestAnExemptionRequestTheSchemaRefusesFailsTheCheck(t *testing.T) {
	document := createExemptionMutation()
	valid := map[string]interface{}{"input": map[string]interface{}{
		"effect": "ENFORCE_IF_NEW", "reason": "why", "guardrails": []interface{}{"1"}, "resourceFilter": "tags:a=b"}}
	assert.NoError(t, schemacheck.Check(document, valid))

	extra := map[string]interface{}{"input": map[string]interface{}{
		"effect": "CHECK", "reason": "why", "guardrails": []interface{}{"1"}, "resourceFilter": "tags:a=b", "gracePeriod": "1d"}}
	assert.Error(t, schemacheck.Check(document, extra))

	wrongEffect := map[string]interface{}{"input": map[string]interface{}{
		"effect": "enforce if new", "reason": "why", "guardrails": []interface{}{"1"}, "resourceFilter": "tags:a=b"}}
	assert.Error(t, schemacheck.Check(document, wrongEffect))

	noGuardrails := map[string]interface{}{"input": map[string]interface{}{"effect": "CHECK", "reason": "why"}}
	assert.Error(t, schemacheck.Check(document, noGuardrails))
}

// The schema holds the exemption's types, so an exemption document with a field it lacks is refused rather than passed
// for want of anything to compare it with.
func TestAnExemptionDocumentWithAMisspelledFieldFailsTheCheck(t *testing.T) {
	document := strings.Replace(readExemptionQuery(), "resourceFilterId", "resourceFiltreId", 1)
	_, err := schemacheck.MinimalVariables(document)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), `Cannot query field "resourceFiltreId" on type "Exemption"`)

	document = strings.Replace(createExemptionMutation(), "createExemption", "createExemptions", 1)
	_, err = schemacheck.MinimalVariables(document)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), `Cannot query field "createExemptions" on type "Mutation"`)
}
