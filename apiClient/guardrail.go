package apiClient

import (
	"errors"
	"fmt"
	"sort"
)

var ErrGuardrailNotFound = errors.New("guardrail not found")

func IsGuardrailNotFound(err error) bool {
	return errors.Is(err, ErrGuardrailNotFound)
}

func (client *Client) CreateGuardrail(input map[string]interface{}) (string, error) {
	responseData := &GuardrailResponse{}
	variables := map[string]interface{}{"input": input}

	if err := client.doRequest(createGuardrailMutation(), variables, responseData); err != nil {
		return "", fmt.Errorf("error creating guardrail: %s", err.Error())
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

	query := readGuardrailQuery()
	supported, err := client.GuardrailSupportsResourceTypes()
	if err != nil {
		return nil, fmt.Errorf("error reading guardrail: %s", err.Error())
	}
	if supported {
		query = readGuardrailWithDataQuery()
	}
	if err := client.doRequest(query, map[string]interface{}{"id": id}, responseData); err != nil {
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
// as a null one.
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
		return fmt.Errorf("error updating guardrail: %s", err.Error())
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
