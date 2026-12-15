package turbot

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/go-yaml/yaml"
	"github.com/hashicorp/terraform/helper/schema"
)

// What notification plans and templates share: the checks on titles and descriptions, and rules,
// reminders and the like that are written as one YAML or JSON value.

const (
	notificationTitleMax       = 64
	notificationDescriptionMax = 1024
)

// parseNotificationData reads a value written as JSON or YAML and returns it in one canonical
// form: objects keyed by strings and every number a float, as JSON would hold it. Two values that
// hold the same data are equal in this form, whatever their quoting, layout or number format.
func parseNotificationData(text string) (interface{}, error) {
	var parsed interface{}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		parsed = nil
		if yamlErr := yaml.Unmarshal([]byte(text), &parsed); yamlErr != nil {
			return nil, fmt.Errorf("is not valid YAML or JSON: %s", yamlErr)
		}
	}
	encoded, err := json.Marshal(stringKeys(parsed))
	if err != nil {
		return nil, fmt.Errorf("cannot be written as JSON: %s", err)
	}
	var canonical interface{}
	if err := json.Unmarshal(encoded, &canonical); err != nil {
		return nil, err
	}
	return canonical, nil
}

// stringKeys turns the maps YAML reads, keyed by interface{}, into maps keyed by strings.
func stringKeys(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[interface{}]interface{}:
		converted := make(map[string]interface{}, len(typed))
		for key, item := range typed {
			converted[fmt.Sprint(key)] = stringKeys(item)
		}
		return converted
	case map[string]interface{}:
		converted := make(map[string]interface{}, len(typed))
		for key, item := range typed {
			converted[key] = stringKeys(item)
		}
		return converted
	case []interface{}:
		converted := make([]interface{}, len(typed))
		for i, item := range typed {
			converted[i] = stringKeys(item)
		}
		return converted
	}
	return value
}

// notificationDataEqual is true when both texts hold the same data.
func notificationDataEqual(a, b string) bool {
	if a == b {
		return true
	}
	left, err := parseNotificationData(a)
	if err != nil {
		return false
	}
	right, err := parseNotificationData(b)
	if err != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// notificationListInput is the list a rules or reminders argument sends. It is never a nil slice,
// which would be sent as null: an empty list is how reminders are turned off.
func notificationListInput(argument, text string) ([]interface{}, error) {
	parsed, err := parseNotificationData(text)
	if err != nil {
		return nil, fmt.Errorf("%s %s", argument, err)
	}
	list, ok := parsed.([]interface{})
	if !ok {
		return nil, fmt.Errorf("%s must be a list, written as YAML or JSON", argument)
	}
	if list == nil {
		list = []interface{}{}
	}
	return list, nil
}

func validateNotificationList(value interface{}, key string) ([]string, []error) {
	if _, err := notificationListInput(key, value.(string)); err != nil {
		return nil, []error{err}
	}
	return nil, nil
}

func suppressIfNotificationDataEqual(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && new != "" && notificationDataEqual(old, new)
}

// notificationDataText is the text a read keeps in state: the prior value when it holds the same
// data, so a value written in another form shows no change, and JSON otherwise.
func notificationDataText(value interface{}, prior string) string {
	if value == nil {
		return ""
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	if prior != "" {
		if priorData, err := parseNotificationData(prior); err == nil {
			if canonical, err := parseNotificationData(string(encoded)); err == nil && reflect.DeepEqual(priorData, canonical) {
				return prior
			}
		}
	}
	return string(encoded)
}

func validateNotificationTitle(value interface{}, key string) ([]string, []error) {
	title := strings.TrimSpace(value.(string))
	if title == "" {
		return nil, []error{fmt.Errorf("%s cannot be empty", key)}
	}
	if utf8.RuneCountInString(title) > notificationTitleMax {
		return nil, []error{fmt.Errorf("%s is at most %d characters, got %d", key, notificationTitleMax, utf8.RuneCountInString(title))}
	}
	return nil, nil
}

func validateNotificationDescription(value interface{}, key string) ([]string, []error) {
	description := strings.TrimSpace(value.(string))
	if utf8.RuneCountInString(description) > notificationDescriptionMax {
		return nil, []error{fmt.Errorf("%s is at most %d characters, got %d", key, notificationDescriptionMax, utf8.RuneCountInString(description))}
	}
	return nil, nil
}

// The server trims titles and descriptions, so a difference only in the spaces at either end is
// no change.
func suppressIfNotificationTextTrimmedEqual(_, old, new string, _ *schema.ResourceData) bool {
	return strings.TrimSpace(old) == strings.TrimSpace(new)
}

// notificationText is the text a read keeps in state: the prior value when it differs from the
// server's only in the spaces at either end.
func notificationText(server, prior string) string {
	if strings.TrimSpace(prior) == server {
		return prior
	}
	return server
}

func notificationStringList(values []string) []interface{} {
	list := make([]interface{}, 0, len(values))
	for _, value := range values {
		list = append(list, value)
	}
	return list
}

func validateNotificationEnum(allowed ...string) schema.SchemaValidateFunc {
	return func(value interface{}, key string) ([]string, []error) {
		got, _ := value.(string)
		for _, option := range allowed {
			if got == option {
				return nil, nil
			}
		}
		return nil, []error{fmt.Errorf("%s must be one of %s, got %q", key, strings.Join(allowed, ", "), got)}
	}
}
