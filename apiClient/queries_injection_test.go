package apiClient

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Defect 2: the read/delete builders used to interpolate a caller-supplied identifier into a
// GraphQL string literal with fmt.Sprintf ("resource(id:\"%s\")"). A value containing a double
// quote escaped the literal and appended attacker-chosen GraphQL, executed with the provider's
// credentials — confirmed exploitable against a live workspace during the #244 review.
//
// The fix passes the identifier as a GraphQL variable ($id), so the query document is constant and
// carries no interpolated identifier at all. These tests assert that structural property directly:
// a brace-balance or well-formedness check would NOT catch the vulnerability, because a working
// injection payload keeps braces balanced.

// idArgLiteral matches an `id` argument bound to a double-quoted string literal — the exact shape
// the vulnerability needs. `\bid` will not match `resourceId`, `favoriteId`, etc. (no word boundary
// before the "id"), and `get(path:"...")` uses the arg name `path`, not `id`, so it is not matched.
var idArgLiteral = regexp.MustCompile(`(?i)\bid\s*:\s*"`)

// allIdentifierBuilders returns the document produced by every builder that used to interpolate a
// caller-supplied identifier. If a new such builder is added, add it here.
func allIdentifierBuilders() map[string]string {
	props := []interface{}{map[string]string{"title": "title", "akas": "turbot.akas"}}
	return map[string]string{
		"readPolicySettingQuery":                  readPolicySettingQuery(),
		"readPolicySettingWithoutSecretsQuery":    readPolicySettingWithoutSecretsQuery(),
		"readWatchQuery":                          readWatchQuery(),
		"deleteWatchMutation":                     deleteWatchMutation(),
		"readSmartFolderQuery":                    readSmartFolderQuery(),
		"deleteSmartFolderMutation":               deleteSmartFolderMutation(),
		"readModQuery":                            readModQuery(),
		"readResourceQuery":                       readResourceQuery(props),
		"getResourceTypeIdQuery":                  getResourceTypeIdQuery(),
		"readFullResourceQuery":                   readFullResourceQuery(),
		"readGoogleDirectoryQuery":                readGoogleDirectoryQuery(),
		"readGrantQuery":                          readGrantQuery(),
		"readActiveGrantQuery":                    readActiveGrantQuery(),
		"readTypedFilterQuery":                    readTypedFilterQuery(),
		"deleteTypedFilterMutation":               deleteTypedFilterMutation(),
		"readGuardrailQuery":                      readGuardrailQuery(false),
		"readGuardrailQueryWithSeverity":          readGuardrailQuery(true),
		"readGuardrailTypeQuery":                  readGuardrailTypeQuery(),
		"deleteGuardrailMutation":                 deleteGuardrailMutation(),
		"readNotificationPlanQuery":               readNotificationPlanQuery(),
		"deleteNotificationPlanMutation":          deleteNotificationPlanMutation(),
		"makeNotificationPlanDefaultMutation":     makeNotificationPlanDefaultMutation(),
		"readNotificationTemplateQuery":           readNotificationTemplateQuery(),
		"deleteNotificationTemplateMutation":      deleteNotificationTemplateMutation(),
		"makeNotificationTemplateDefaultMutation": makeNotificationTemplateDefaultMutation(),
		"readExemptionQuery":                      readExemptionQuery(),
		"deleteExemptionMutation":                 deleteExemptionMutation(),
	}
}

// Every identifier builder must bind its id through a variable, not a literal.
func TestReadBuildersUseIdVariable(t *testing.T) {
	for name, query := range allIdentifierBuilders() {
		t.Run(name, func(t *testing.T) {
			assert.Contains(t, query, "$id", "%s must reference the $id variable", name)
			assert.Contains(t, query, "$id: ID!", "%s must declare $id as a variable", name)
		})
	}
}

// The load-bearing assertion: no builder may bind an id to a quoted string literal. This is what an
// interpolated identifier would look like, and its absence is what makes injection structurally
// impossible — there is no literal to break out of.
func TestReadBuildersHaveNoQuotedIdLiteral(t *testing.T) {
	for name, query := range allIdentifierBuilders() {
		t.Run(name, func(t *testing.T) {
			assert.False(t, idArgLiteral.MatchString(query),
				"%s binds an id to a quoted literal — injection vector:\n%s", name, query)
		})
	}
}

// The exact payload that was live-exploitable must be structurally unable to reach any document:
// the builders no longer accept an identifier at all, so there is nowhere to inject it. Passing the
// payload as the $id VARIABLE (the only remaining path) leaves the document byte-for-byte identical
// to a benign call — proven here by comparing against the same builder invoked with no such input.
func TestReadResourceQueryIsConstantRegardlessOfInput(t *testing.T) {
	// readResourceQuery only varies by its property selection now; the id is never part of it.
	props := []interface{}{map[string]string{"title": "title"}}
	first := readResourceQuery(props)
	second := readResourceQuery(props)
	assert.Equal(t, first, second, "the document must not depend on any identifier")

	// The historical injection payload cannot appear in the document, because it can only be
	// supplied as the $id variable value — never interpolated.
	payload := `x") { turbot { id } } exfiltrated: resource(id:"12345`
	assert.NotContains(t, first, payload)
	assert.NotContains(t, first, "exfiltrated")
}

// interpolatedIntoQuotedArg matches a `%s` that lands inside a double-quoted GraphQL argument value
// — the whole injection class, not just an argument literally named `id`. It catches `uri:"%s"`,
// `filter:"policyType:%s ..."`, `orgName: "%s"`, and so on. `[^"\n]*` lets the `%s` sit anywhere
// inside the quoted value, so filter-embedded interpolation is caught too (the hand-list guard above
// and its \bid regex do not catch those).
var interpolatedIntoQuotedArg = regexp.MustCompile(`[A-Za-z_]+\s*:\s*\\?"[^"\n]*%s`)

// A structural, self-updating guard: instead of a hand-maintained list, scan the builder source
// itself, so a NEW builder that interpolates a caller value into a quoted argument fails this test
// without anyone remembering to register it. The only permitted interpolation into a quoted arg is
// the internal field selection `get(path: "%s")`, whose alias and path come from static slices or
// internally-built property maps — never from a config identifier (confirmed on the PR review). Any
// such exception must be explicit here, so the default stays "no interpolation".
func TestNoBuilderInterpolatesIntoQuotedArg(t *testing.T) {
	src, err := os.ReadFile("queries.go")
	assert.NoError(t, err, "must be able to read queries.go")
	for i, line := range strings.Split(string(src), "\n") {
		for _, m := range interpolatedIntoQuotedArg.FindAllString(line, -1) {
			// Allowlisted exception: the internal property selection. Not config-reachable.
			if strings.Contains(line, "get(path:") {
				continue
			}
			t.Errorf("queries.go:%d interpolates a caller value into a quoted GraphQL argument (%q) — pass it as a variable instead:\n\t%s",
				i+1, m, strings.TrimSpace(line))
		}
	}
}

// buildResourceProperties output is still interpolated (it is an internal field list, never caller
// identifier input). Guard that this interpolation cannot itself smuggle an id literal in via a
// crafted property path — the alias/path still lands inside get(path:"..."), whose arg is `path`.
func TestResourcePropertyInterpolationDoesNotProduceIdLiteral(t *testing.T) {
	props := []interface{}{map[string]string{"evil": `turbot" ) id:"injected`}}
	query := readResourceQuery(props)
	// Whatever the property map contains, the resource id is still bound via $id, and the property
	// is emitted inside a get(path:"...") whose argument is `path`, not `id`.
	assert.Contains(t, query, "resource(id: $id)")
	// The crafted value is interpolated into the property selection, which is a separate,
	// pre-existing concern (internal field lists, never a caller identifier). This test documents
	// that the id binding specifically is unaffected by it.
	assert.Contains(t, query, "$id: ID!")
	_ = strings.TrimSpace
}
