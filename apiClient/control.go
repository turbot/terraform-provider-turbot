package apiClient

import (
	"encoding/json"
	"fmt"
)

// quoted writes a value as a GraphQL string, escaped, so a value with a quote in it stays inside the string.
func quoted(value string) string {
	text, _ := json.Marshal(value) // a string always marshals
	return string(text)
}

// ControlIdArgument is the argument that reads the control with this id: id: "<id>".
func ControlIdArgument(id string) string {
	return "id: " + quoted(id)
}

// ControlTypeArgument is the argument that reads the control of a type on a resource: uri: "<type>", resourceId: "<id>".
func ControlTypeArgument(uri, resourceId string) string {
	return "uri: " + quoted(uri) + ", resourceId: " + quoted(resourceId)
}

func (client *Client) ReadControl(args string) (*Control, error) {
	query := readControlQuery(args)
	var responseData = &ReadControlResponse{}

	// execute api call
	err := client.doRequest(query, nil, responseData)
	if err != nil {
		return nil, fmt.Errorf("error reading control: %s", err.Error())
	}
	control := responseData.Control

	return &control, nil
}

func (client *Client) MuteControl(input map[string]interface{}) (*MuteControl, error) {
	query := muteControlMutation()
	responseData := &MuteControlResponse{}
	variables := map[string]interface{}{
		"input": input,
	}

	// execute api call
	if err := client.doRequest(query, variables, responseData); err != nil {
		return nil, client.handleUpdateError(err, input, "control")
	}
	return &responseData.MuteControl, nil
}

func (client *Client) UnMuteControl(input map[string]interface{}) (*MuteControl, error) {
	query := unMuteControlMutation()
	responseData := &MuteControlResponse{}
	variables := map[string]interface{}{
		"input": input,
	}

	// execute api call
	if err := client.doRequest(query, variables, responseData); err != nil {
		return nil, client.handleUpdateError(err, input, "control")
	}
	return &responseData.MuteControl, nil
}
