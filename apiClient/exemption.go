package apiClient

import (
	"errors"
	"fmt"
	"sort"
)

var ErrExemptionNotFound = errors.New("exemption not found")

func IsExemptionNotFound(err error) bool {
	return errors.Is(err, ErrExemptionNotFound)
}

// CreateExemption returns the new exemption's id.
func (client *Client) CreateExemption(input map[string]interface{}) (string, error) {
	responseData := &ExemptionResponse{}

	if err := client.doRequest(createExemptionMutation(), map[string]interface{}{"input": input}, responseData); err != nil {
		return "", fmt.Errorf("error creating exemption: %s", err.Error())
	}
	if responseData.Exemption == nil || responseData.Exemption.Turbot.Id == "" {
		return "", errors.New("error creating exemption: the server returned no exemption")
	}
	return responseData.Exemption.Turbot.Id, nil
}

// ReadExemption returns ErrExemptionNotFound when the id names nothing, or names something that is
// not an exemption. It reads the exemption's guardrails a page at a time until `paging.next` is
// empty, and returns their ids sorted.
func (client *Client) ReadExemption(id string) (*Exemption, error) {
	var exemption *Exemption
	var guardrailIds []string
	cursor := ""
	for {
		responseData := &ExemptionResponse{}
		variables := map[string]interface{}{"id": id}
		if cursor != "" {
			variables["paging"] = cursor
		}
		if err := client.doRequest(readExemptionQuery(), variables, responseData); err != nil {
			return nil, fmt.Errorf("error reading exemption: %s", err.Error())
		}
		page := responseData.Exemption
		// A null answer on a later page means the exemption went while it was being read.
		if page == nil || page.Turbot.Id == "" {
			return nil, fmt.Errorf("%w: %s", ErrExemptionNotFound, id)
		}
		if exemption == nil {
			exemption = page
		}
		for _, item := range page.Guardrails.Items {
			if item.Turbot.Id != "" {
				guardrailIds = append(guardrailIds, item.Turbot.Id)
			}
		}
		next := page.Guardrails.Paging.Next
		if next == "" || next == cursor {
			break
		}
		cursor = next
	}
	sort.Strings(guardrailIds)
	exemption.GuardrailIds = guardrailIds
	exemption.Guardrails.Items = nil
	exemption.Guardrails.Paging.Next = ""
	return exemption, nil
}

// NotificationPlanId is the plan the exemption was given, or "" when it uses the default guardrail
// plan, which is also all a server without plans can hold.
func (exemption *Exemption) NotificationPlanId() string {
	id, _ := exemption.Data["notificationPlanId"].(string)
	return id
}

func (client *Client) UpdateExemption(input map[string]interface{}) error {
	var responseData interface{}

	if err := client.doRequest(updateExemptionMutation(), map[string]interface{}{"input": input}, &responseData); err != nil {
		return fmt.Errorf("error updating exemption: %s", err.Error())
	}
	return nil
}

// DeleteExemption reports an already-deleted exemption as success. A failed delete is followed by
// a read, to tell "already gone" from a real refusal, which reaches the user in the server's words.
// Deleting an exemption changes no guardrail.
func (client *Client) DeleteExemption(id string) error {
	var responseData interface{}

	deleteErr := client.doRequest(deleteExemptionMutation(), map[string]interface{}{"id": id}, &responseData)
	if deleteErr == nil {
		return nil
	}
	if _, readErr := client.ReadExemption(id); IsExemptionNotFound(readErr) {
		return nil
	}
	return fmt.Errorf("error deleting exemption: %s", deleteErr.Error())
}
