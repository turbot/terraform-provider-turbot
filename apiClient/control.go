package apiClient

import (
	"encoding/json"
	"fmt"
)

// ControlIdArgument is the argument that reads the control with this id: id: "<id>". The id is written as a quoted
// string, escaped, so a value with a quote in it stays inside the string.
func ControlIdArgument(id string) string {
	quoted, _ := json.Marshal(id) // a string always marshals
	return "id: " + string(quoted)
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
