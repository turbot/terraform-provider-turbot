package apiClient

import (
	"errors"
	"fmt"
)

var ErrNotificationPlanNotFound = errors.New("notification plan not found")

func IsNotificationPlanNotFound(err error) bool {
	return errors.Is(err, ErrNotificationPlanNotFound)
}

// BuiltInNotificationPlanAka is the aka of the built-in plan of a kind. Built-in plans are never
// changed or deleted; making one the default again is how a workspace plan stops being the default.
func BuiltInNotificationPlanAka(kind string) string {
	return "turbot://notificationPlan/" + kind
}

// CreateNotificationPlan returns the new plan's id.
func (client *Client) CreateNotificationPlan(input map[string]interface{}) (string, error) {
	responseData := &NotificationPlanResponse{}

	if err := client.doRequest(createNotificationPlanMutation(), map[string]interface{}{"input": input}, responseData); err != nil {
		return "", notificationError("creating notification plan", err)
	}
	if responseData.Plan == nil || responseData.Plan.Id == "" {
		return "", errors.New("error creating notification plan: the server returned no plan")
	}
	return responseData.Plan.Id, nil
}

// ReadNotificationPlan takes an id or an aka. It returns ErrNotificationPlanNotFound when the id
// names nothing, which the API answers with a null plan.
func (client *Client) ReadNotificationPlan(id string) (*NotificationPlan, error) {
	responseData := &NotificationPlanResponse{}

	if err := client.doRequest(readNotificationPlanQuery(), map[string]interface{}{"id": id}, responseData); err != nil {
		return nil, notificationError("reading notification plan", err)
	}
	if responseData.Plan == nil || responseData.Plan.Id == "" {
		return nil, fmt.Errorf("%w: %s", ErrNotificationPlanNotFound, id)
	}
	return responseData.Plan, nil
}

// ListNotificationPlans reads every plan, a page at a time.
func (client *Client) ListNotificationPlans() ([]NotificationPlan, error) {
	var plans []NotificationPlan
	cursor := ""
	for {
		responseData := &NotificationPlansResponse{}
		variables := map[string]interface{}{}
		if cursor != "" {
			variables["paging"] = cursor
		}
		if err := client.doRequest(listNotificationPlansQuery(), variables, responseData); err != nil {
			return nil, notificationError("listing notification plans", err)
		}
		plans = append(plans, responseData.Plans.Items...)
		next := responseData.Plans.Paging.Next
		if next == "" || next == cursor {
			return plans, nil
		}
		cursor = next
	}
}

func (client *Client) UpdateNotificationPlan(input map[string]interface{}) error {
	var responseData interface{}

	if err := client.doRequest(updateNotificationPlanMutation(), map[string]interface{}{"input": input}, &responseData); err != nil {
		return notificationError("updating notification plan", err)
	}
	return nil
}

// MakeNotificationPlanDefault takes a plan's id, or the aka of a built-in plan to make that the
// default of its kind again.
func (client *Client) MakeNotificationPlanDefault(id string) error {
	var responseData interface{}

	if err := client.doRequest(makeNotificationPlanDefaultMutation(), map[string]interface{}{"id": id}, &responseData); err != nil {
		return notificationError("making notification plan the default", err)
	}
	return nil
}

// DeleteNotificationPlan reports an already-deleted plan as success. A failed delete is followed by
// a read to tell "already gone" from a refusal (the plan is built in, is the default of its kind, or
// a guardrail or exemption uses it); a refusal reaches the user in the server's words.
func (client *Client) DeleteNotificationPlan(id string) error {
	var responseData interface{}

	deleteErr := client.doRequest(deleteNotificationPlanMutation(), map[string]interface{}{"id": id}, &responseData)
	if deleteErr == nil {
		return nil
	}
	if _, readErr := client.ReadNotificationPlan(id); IsNotificationPlanNotFound(readErr) {
		return nil
	}
	return notificationError("deleting notification plan", deleteErr)
}
