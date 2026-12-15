package apiClient

import (
	"fmt"
	"sync"
)

// inputFieldCache holds what the server said about each input type, so a type is asked about once
// per provider run, however many resources want to know. The lock is held across the request, so
// resources applying in parallel make one request, not one each. A failed request is not kept: the
// next caller asks again.
type inputFieldCache struct {
	mu    sync.Mutex
	types map[string]map[string]bool
}

type inputFieldsResponse struct {
	Type *struct {
		InputFields []struct {
			Name string
		}
	}
}

// InputFields lists the fields of a GraphQL input type, by introspection. A type the server does
// not have gives an empty list, not an error: that is what an older server answers for an input
// it has not added. A feature that depends on a field the server may lack asks here, so a plan on
// an older server can say so, in place of failing at apply with GraphQL's own message.
func (client *Client) InputFields(typeName string) (map[string]bool, error) {
	cache := &client.inputFields
	cache.mu.Lock()
	defer cache.mu.Unlock()

	if fields, ok := cache.types[typeName]; ok {
		return fields, nil
	}
	responseData := &inputFieldsResponse{}
	if err := client.doRequest(inputFieldsQuery(), map[string]interface{}{"name": typeName}, responseData); err != nil {
		return nil, fmt.Errorf("could not ask the server which fields %s has: %s", typeName, err.Error())
	}
	fields := map[string]bool{}
	if responseData.Type != nil {
		for _, field := range responseData.Type.InputFields {
			fields[field.Name] = true
		}
	}
	if cache.types == nil {
		cache.types = map[string]map[string]bool{}
	}
	cache.types[typeName] = fields
	return fields, nil
}

// HasInputField reports whether the server's input type has the field.
func (client *Client) HasInputField(typeName, field string) (bool, error) {
	fields, err := client.InputFields(typeName)
	if err != nil {
		return false, err
	}
	return fields[field], nil
}
