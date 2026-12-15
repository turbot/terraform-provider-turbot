package apiClient

import (
	"errors"
	"fmt"
)

var ErrNotificationTemplateNotFound = errors.New("notification template not found")

func IsNotificationTemplateNotFound(err error) bool {
	return errors.Is(err, ErrNotificationTemplateNotFound)
}

// ShippedNotificationTemplateAka is the aka of the template Guardrails ships for a kind and a
// sender. Shipped templates are read-only; making one the default again is how a workspace template
// stops being the default of its case.
func ShippedNotificationTemplateAka(kind, sender string) string {
	return "turbot://notificationTemplate/" + kind + "/" + sender
}

// CreateNotificationTemplate returns the new template's id.
func (client *Client) CreateNotificationTemplate(input map[string]interface{}) (string, error) {
	responseData := &NotificationTemplateResponse{}

	if err := client.doRequest(createNotificationTemplateMutation(), map[string]interface{}{"input": input}, responseData); err != nil {
		return "", notificationError("creating notification template", err)
	}
	if responseData.Template == nil || responseData.Template.Id == "" {
		return "", errors.New("error creating notification template: the server returned no template")
	}
	return responseData.Template.Id, nil
}

// ReadNotificationTemplate takes an id or an aka. It returns ErrNotificationTemplateNotFound when
// the id names nothing, which the API answers with a null template.
func (client *Client) ReadNotificationTemplate(id string) (*NotificationTemplate, error) {
	responseData := &NotificationTemplateResponse{}

	if err := client.doRequest(readNotificationTemplateQuery(), map[string]interface{}{"id": id}, responseData); err != nil {
		return nil, notificationError("reading notification template", err)
	}
	if responseData.Template == nil || responseData.Template.Id == "" {
		return nil, fmt.Errorf("%w: %s", ErrNotificationTemplateNotFound, id)
	}
	return responseData.Template, nil
}

// ListNotificationTemplates reads every template, a page at a time.
func (client *Client) ListNotificationTemplates() ([]NotificationTemplate, error) {
	var templates []NotificationTemplate
	cursor := ""
	for {
		responseData := &NotificationTemplatesResponse{}
		variables := map[string]interface{}{}
		if cursor != "" {
			variables["paging"] = cursor
		}
		if err := client.doRequest(listNotificationTemplatesQuery(), variables, responseData); err != nil {
			return nil, notificationError("listing notification templates", err)
		}
		templates = append(templates, responseData.Templates.Items...)
		next := responseData.Templates.Paging.Next
		if next == "" || next == cursor {
			return templates, nil
		}
		cursor = next
	}
}

func (client *Client) UpdateNotificationTemplate(input map[string]interface{}) error {
	var responseData interface{}

	if err := client.doRequest(updateNotificationTemplateMutation(), map[string]interface{}{"input": input}, &responseData); err != nil {
		return notificationError("updating notification template", err)
	}
	return nil
}

// MakeNotificationTemplateDefault takes a template's id, or the aka of a shipped template to make
// that the default of its case again. The server first renders the template on a sample of its
// kind and refuses one that fails.
func (client *Client) MakeNotificationTemplateDefault(id string) error {
	var responseData interface{}

	if err := client.doRequest(makeNotificationTemplateDefaultMutation(), map[string]interface{}{"id": id}, &responseData); err != nil {
		return notificationError("making notification template the default", err)
	}
	return nil
}

// DeleteNotificationTemplate reports an already-deleted template as success. A failed delete is
// followed by a read to tell "already gone" from a refusal (the template is shipped, or is the
// default of its case); a refusal reaches the user in the server's words.
func (client *Client) DeleteNotificationTemplate(id string) error {
	var responseData interface{}

	deleteErr := client.doRequest(deleteNotificationTemplateMutation(), map[string]interface{}{"id": id}, &responseData)
	if deleteErr == nil {
		return nil
	}
	if _, readErr := client.ReadNotificationTemplate(id); IsNotificationTemplateNotFound(readErr) {
		return nil
	}
	return notificationError("deleting notification template", deleteErr)
}
