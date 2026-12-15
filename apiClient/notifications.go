package apiClient

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// NotificationsFlagId is the feature flag of the Notifications preview, which notification plans
// and templates are part of.
const NotificationsFlagId = "NOTIFICATIONS_V2"

// NotificationsPreviewOffMessage is what a user is told when the preview is off, whether the
// provider learned it from the feature flag or from the server's own refusal.
const NotificationsPreviewOffMessage = "Notification plans and templates are part of the Notifications preview, which is off in this workspace (feature flag " + NotificationsFlagId + "). Turn the preview on, then run terraform plan again."

// featureFlagCache holds the answer for one feature flag, so it is read once per provider run. The
// lock is held across the request, so resources planning in parallel make one request. A failed
// request is not kept: the next caller asks again.
type featureFlagCache struct {
	mu      sync.Mutex
	known   bool
	enabled bool
}

// NotificationsPreviewEnabled reports whether the Notifications preview (feature flag
// NOTIFICATIONS_V2) is on. It is asked of the server once per provider run.
func (client *Client) NotificationsPreviewEnabled() (bool, error) {
	cache := &client.notificationsPreview
	cache.mu.Lock()
	defer cache.mu.Unlock()

	if cache.known {
		return cache.enabled, nil
	}
	responseData := &FeatureFlagResponse{}
	if err := client.doRequest(featureFlagQuery(), map[string]interface{}{"flagId": NotificationsFlagId}, responseData); err != nil {
		return false, fmt.Errorf("could not ask the server whether the Notifications preview is on: %s", err.Error())
	}
	// A server that answers null for the flag does not know it, which is as good as off.
	cache.enabled = responseData.FeatureFlag != nil && responseData.FeatureFlag.Enabled
	cache.known = true
	return cache.enabled, nil
}

// NotificationPlansSupported reports whether the server's API has notification plans: both the
// create and the update input exist. Guardrails 5.61 has neither. Asked once per provider run.
func (client *Client) NotificationPlansSupported() (bool, error) {
	return client.hasInputFields([][2]string{
		{"CreateNotificationPlanInput", "kind"},
		{"UpdateNotificationPlanInput", "rules"},
	})
}

// NotificationTemplatesSupported is the same question for notification templates.
func (client *Client) NotificationTemplatesSupported() (bool, error) {
	return client.hasInputFields([][2]string{
		{"CreateNotificationTemplateInput", "sender"},
		{"UpdateNotificationTemplateInput", "sender"},
	})
}

// hasInputFields is true when every input type has its field. Types are asked in order and the
// first one the server lacks ends the questions.
func (client *Client) hasInputFields(wanted [][2]string) (bool, error) {
	for _, want := range wanted {
		has, err := client.HasInputField(want[0], want[1])
		if err != nil || !has {
			return false, err
		}
	}
	return true, nil
}

// RequireNotificationPlans is the check a plan, an apply and a read of a data source make before
// they use notification plans: the server's API has them, and the Notifications preview is on.
func (client *Client) RequireNotificationPlans(resource string) error {
	supported, err := client.NotificationPlansSupported()
	if err != nil {
		return err
	}
	if !supported {
		return client.notificationsUnsupported(resource, "notification plans")
	}
	return client.requireNotificationsPreview()
}

// RequireNotificationTemplates is the same check for notification templates.
func (client *Client) RequireNotificationTemplates(resource string) error {
	supported, err := client.NotificationTemplatesSupported()
	if err != nil {
		return err
	}
	if !supported {
		return client.notificationsUnsupported(resource, "notification templates")
	}
	return client.requireNotificationsPreview()
}

func (client *Client) requireNotificationsPreview() error {
	enabled, err := client.NotificationsPreviewEnabled()
	if err != nil {
		return err
	}
	if !enabled {
		return errors.New(NotificationsPreviewOffMessage)
	}
	return nil
}

func (client *Client) notificationsUnsupported(resource, what string) error {
	if version, err := client.GetTurbotWorkspaceVersion(); err == nil && version != nil {
		return fmt.Errorf("%s needs Guardrails 5.63 or later. This workspace runs %s, whose API has no %s.", resource, version.String(), what)
	}
	return fmt.Errorf("%s needs Guardrails 5.63 or later. This workspace's API has no %s.", resource, what)
}

// notificationError wraps a failed notification call with what was being done. The server's own
// refusal for a preview that is off is said in the provider's words, the same as the check at plan.
func notificationError(doing string, err error) error {
	if strings.Contains(err.Error(), NotificationsFlagId) {
		return errors.New(NotificationsPreviewOffMessage)
	}
	return fmt.Errorf("error %s: %s", doing, err.Error())
}
