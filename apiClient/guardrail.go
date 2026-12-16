package apiClient

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// GuardrailSeverities are the levels a guardrail can set for itself, which is the Guardrails
// GuardrailSeverity enum.
var GuardrailSeverities = []string{"CRITICAL", "HIGH", "MEDIUM", "LOW", "INFO"}

var ErrGuardrailNotFound = errors.New("guardrail not found")

func IsGuardrailNotFound(err error) bool {
	return errors.Is(err, ErrGuardrailNotFound)
}

func (client *Client) CreateGuardrail(input map[string]interface{}) (string, error) {
	responseData := &GuardrailResponse{}
	variables := map[string]interface{}{"input": input}

	if err := client.doRequest(createGuardrailMutation(), variables, responseData); err != nil {
		return "", guardrailError("creating guardrail", err)
	}
	if responseData.Guardrail == nil || responseData.Guardrail.Turbot.Id == "" {
		return "", errors.New("error creating guardrail: the server returned no guardrail")
	}
	return responseData.Guardrail.Turbot.Id, nil
}

// ReadGuardrail returns ErrGuardrailNotFound when the id names nothing, or names a resource that is
// not a guardrail.
func (client *Client) ReadGuardrail(id string) (*Guardrail, error) {
	responseData := &GuardrailResponse{}

	if err := client.doRequest(readGuardrailQuery(client.guardrailReadsSeverity()), map[string]interface{}{"id": id}, responseData); err != nil {
		return nil, fmt.Errorf("error reading guardrail: %s", err.Error())
	}
	guardrail := responseData.Guardrail
	if guardrail == nil || guardrail.Type == nil || guardrail.Type.Uri == "" {
		return nil, fmt.Errorf("%w: %s", ErrGuardrailNotFound, id)
	}
	return guardrail, nil
}

// ResourceTypes is the resource types the guardrail is limited to, sorted. It is empty
// when the guardrail covers every type, which the API reports as no `resourceTypes` in `data`, or
// as a null one. A server whose API has no resource types holds none in `data`, so every guardrail
// on it reads as covering every type.
func (guardrail *Guardrail) ResourceTypes() []string {
	types := []string{}
	list, _ := guardrail.Data["resourceTypes"].([]interface{})
	for _, item := range list {
		if uri, ok := item.(string); ok && uri != "" {
			types = append(types, uri)
		}
	}
	sort.Strings(types)
	return types
}

// GuardrailSupportsResourceTypes reports whether the server's guardrail API can limit a guardrail
// to chosen resource types: both the create and the update input take `resourceTypes`. Guardrails
// 5.61 does not. It is asked of the server once per provider run.
func (client *Client) GuardrailSupportsResourceTypes() (bool, error) {
	for _, inputType := range []string{"CreateGuardrailInput", "UpdateGuardrailInput"} {
		has, err := client.HasInputField(inputType, "resourceTypes")
		if err != nil || !has {
			return false, err
		}
	}
	return true, nil
}

// NotificationPlanId is the notification plan the guardrail chose, empty when it follows the
// default guardrail plan. The server holds it as the `notificationPlanId` key of `data`, which is
// absent or null when none is chosen. The plan in use, which may be the default, is not it.
func (guardrail *Guardrail) NotificationPlanId() string {
	id, _ := guardrail.Data["notificationPlanId"].(string)
	return id
}

// GuardrailSupportsSeverity reports whether the server's guardrail API has a severity: both the
// create and the update input take `severity`, and a guardrail reads with one. Guardrails 5.61 does
// not. It is asked of the server once per provider run.
func (client *Client) GuardrailSupportsSeverity() (bool, error) {
	return client.guardrailInputsHave("severity")
}

// GuardrailSupportsNotificationPlan is the same question for `notificationPlanId`.
func (client *Client) GuardrailSupportsNotificationPlan() (bool, error) {
	return client.guardrailInputsHave("notificationPlanId")
}

func (client *Client) guardrailInputsHave(field string) (bool, error) {
	return client.hasInputFields([][2]string{{"CreateGuardrailInput", field}, {"UpdateGuardrailInput", field}})
}

// guardrailReadsSeverity says whether a read of a guardrail selects `severity`. A server that cannot
// be asked is read as one without it, which is how a guardrail read before the field existed: a
// refresh then needs no more than it did, and a configuration that sets severity has already been
// refused or has failed at plan, where the same question is asked and its failure is said.
func (client *Client) guardrailReadsSeverity() bool {
	supported, err := client.GuardrailSupportsSeverity()
	return err == nil && supported
}

// RequireGuardrailSeverity is the check a plan and an apply make before they set a guardrail's
// severity: the server's API has one.
func (client *Client) RequireGuardrailSeverity() error {
	supported, err := client.GuardrailSupportsSeverity()
	if err != nil {
		return err
	}
	if !supported {
		return client.guardrailArgumentUnsupported("severity", "a severity on a guardrail", "follows its type's severity")
	}
	return nil
}

// RequireGuardrailNotificationPlan is the same check for the notification plan of a guardrail,
// which is part of the Notifications preview: the server's API has it, and the preview is on.
func (client *Client) RequireGuardrailNotificationPlan() error {
	supported, err := client.GuardrailSupportsNotificationPlan()
	if err != nil {
		return err
	}
	if !supported {
		return client.guardrailArgumentUnsupported("notification_plan_id", "a notification plan on a guardrail", "follows the default guardrail plan")
	}
	if err := client.requireNotificationsPreview(); err != nil {
		return fmt.Errorf("notification_plan_id: %s", err.Error())
	}
	return nil
}

func (client *Client) guardrailArgumentUnsupported(argument, what, instead string) error {
	if version, err := client.GetTurbotWorkspaceVersion(); err == nil && version != nil {
		return fmt.Errorf("%s needs Guardrails 5.63 or later. This workspace runs %s, whose API has no %s. Remove %s, and the guardrail %s.", argument, version.String(), what, argument, instead)
	}
	return fmt.Errorf("%s needs Guardrails 5.63 or later. This workspace's API has no %s. Remove %s, and the guardrail %s.", argument, what, argument, instead)
}

// guardrailError wraps a failed write with what was being done. A server that refuses a notification
// plan because the preview went off after the plan is said in the provider's words, the same as the
// check at plan.
func guardrailError(doing string, err error) error {
	if strings.Contains(err.Error(), NotificationsFlagId) {
		return errors.New(NotificationsPreviewOffMessage)
	}
	return fmt.Errorf("error %s: %s", doing, err.Error())
}

func (client *Client) ReadGuardrailType(uri string) (*GuardrailType, error) {
	responseData := &GuardrailTypeResponse{}

	if err := client.doRequest(readGuardrailTypeQuery(), map[string]interface{}{"id": uri}, responseData); err != nil {
		return nil, fmt.Errorf("error reading guardrail type %s: %s", uri, err.Error())
	}
	if responseData.GuardrailType == nil || responseData.GuardrailType.Uri == "" {
		return nil, fmt.Errorf("guardrail type %s not found. Is the mod installed?", uri)
	}
	return responseData.GuardrailType, nil
}

func (client *Client) UpdateGuardrail(input map[string]interface{}) error {
	var responseData interface{}
	variables := map[string]interface{}{"input": input}

	if err := client.doRequest(updateGuardrailMutation(), variables, &responseData); err != nil {
		return guardrailError("updating guardrail", err)
	}
	return nil
}

// DeleteGuardrail reports an already-deleted guardrail as success. A delete of a missing id is
// answered with BAD_USER_INPUT rather than NOT_FOUND, so a failed delete is followed by a read.
func (client *Client) DeleteGuardrail(id string) error {
	var responseData interface{}

	deleteErr := client.doRequest(deleteGuardrailMutation(), map[string]interface{}{"id": id}, &responseData)
	if deleteErr == nil {
		return nil
	}
	if _, readErr := client.ReadGuardrail(id); IsGuardrailNotFound(readErr) {
		return nil
	}
	return fmt.Errorf("error deleting guardrail: %s", deleteErr.Error())
}
