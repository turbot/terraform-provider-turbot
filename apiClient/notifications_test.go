package apiClient

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Every value of a notification query or mutation reaches the server as a variable: the documents
// are constant, with no string literal in them to break out of.
func TestNotificationDocumentsHoldNoStringLiteral(t *testing.T) {
	documents := map[string]string{
		"featureFlag":     featureFlagQuery(),
		"createPlan":      createNotificationPlanMutation(),
		"readPlan":        readNotificationPlanQuery(),
		"listPlans":       listNotificationPlansQuery(),
		"updatePlan":      updateNotificationPlanMutation(),
		"deletePlan":      deleteNotificationPlanMutation(),
		"defaultPlan":     makeNotificationPlanDefaultMutation(),
		"createTemplate":  createNotificationTemplateMutation(),
		"readTemplate":    readNotificationTemplateQuery(),
		"listTemplates":   listNotificationTemplatesQuery(),
		"updateTemplate":  updateNotificationTemplateMutation(),
		"deleteTemplate":  deleteNotificationTemplateMutation(),
		"defaultTemplate": makeNotificationTemplateDefaultMutation(),
	}
	for name, document := range documents {
		assert.NotContains(t, document, `"`, "%s must hold no string literal", name)
	}
}

// Plans and templates are written with their own mutations, never the generic resource ones.
func TestNotificationDocumentsUseTheirOwnOperations(t *testing.T) {
	for document, operation := range map[string]string{
		createNotificationPlanMutation():          "createNotificationPlan(input: $input)",
		updateNotificationPlanMutation():          "updateNotificationPlan(input: $input)",
		deleteNotificationPlanMutation():          "deleteNotificationPlan(input: {id: $id})",
		makeNotificationPlanDefaultMutation():     "makeNotificationPlanDefault(input: {id: $id})",
		createNotificationTemplateMutation():      "createNotificationTemplate(input: $input)",
		updateNotificationTemplateMutation():      "updateNotificationTemplate(input: $input)",
		deleteNotificationTemplateMutation():      "deleteNotificationTemplate(input: {id: $id})",
		makeNotificationTemplateDefaultMutation(): "makeNotificationTemplateDefault(input: {id: $id})",
	} {
		assert.Contains(t, document, operation)
		for _, generic := range []string{"createResource", "updateResource", "putResource", "deleteResource"} {
			assert.False(t, strings.Contains(document, generic), "%s must not use %s", operation, generic)
		}
	}
}

// A read asks for a null answer on a missing object, so "gone" is decided by the shape of the reply.
func TestNotificationReadsAskForANullOnAMissingObject(t *testing.T) {
	assert.Contains(t, readNotificationPlanQuery(), "notFound: RETURN_NULL")
	assert.Contains(t, readNotificationTemplateQuery(), "notFound: RETURN_NULL")
}

func TestNotificationErrorSaysThePreviewIsOffInTheProvidersWords(t *testing.T) {
	err := notificationError("creating notification plan", assertError("Forbidden: feature flag NOTIFICATIONS_V2 is off"))

	assert.EqualError(t, err, NotificationsPreviewOffMessage)
	assert.EqualError(t, notificationError("creating notification plan", assertError("boom")), "error creating notification plan: boom")
}

type assertError string

func (e assertError) Error() string { return string(e) }
