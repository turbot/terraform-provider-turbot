package turbot

import (
	"fmt"
	"log"
	"strings"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

const notificationTemplateResourceName = "turbot_notification_template"

var (
	notificationTemplateKinds   = []string{"episode", "announcement", "batchedMessages", "accountSummary", "adminSummary"}
	notificationTemplateSenders = []string{"email", "slack"}
	// Slack takes only these two kinds. Email takes all five, which with these two makes the seven
	// cases a template can be written for.
	notificationSlackKinds = []string{"episode", "announcement"}
)

func notificationTemplateSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"title": {
			Type:             schema.TypeString,
			Required:         true,
			ValidateFunc:     validateNotificationTitle,
			DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
		},
		"description": {
			Type:             schema.TypeString,
			Optional:         true,
			ValidateFunc:     validateNotificationDescription,
			DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
		},
		"kind": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validateNotificationEnum(notificationTemplateKinds...),
		},
		"sender": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validateNotificationEnum(notificationTemplateSenders...),
		},
		"subject": {
			Type:     schema.TypeString,
			Optional: true,
		},
		"body": {
			Type:     schema.TypeString,
			Required: true,
		},
		"is_default": {
			Type:     schema.TypeBool,
			Optional: true,
		},
	}
}

func resourceTurbotNotificationTemplate() *schema.Resource {
	return &schema.Resource{
		Create:        resourceTurbotNotificationTemplateCreate,
		Read:          resourceTurbotNotificationTemplateRead,
		Update:        resourceTurbotNotificationTemplateUpdate,
		Delete:        resourceTurbotNotificationTemplateDelete,
		CustomizeDiff: resourceTurbotNotificationTemplateCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotNotificationTemplateImport,
		},
		Schema: notificationTemplateSchema(),
	}
}

func resourceTurbotNotificationTemplateCustomizeDiff(d *schema.ResourceDiff, meta interface{}) error {
	// With no client (a plan made without one) the server checks pass, and apply makes them again.
	if client, ok := meta.(*apiClient.Client); ok && client != nil {
		if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
			return err
		}
	}
	if !d.NewValueKnown("sender") {
		return nil
	}
	sender := d.Get("sender").(string)
	if sender == "slack" && d.NewValueKnown("kind") {
		if kind := d.Get("kind").(string); kind != "" && !helpers.SliceContains(notificationSlackKinds, kind) {
			return fmt.Errorf("a Slack template is for the %s kinds only: kind %q is sent by email. Set sender to \"email\", or kind to one of %s", strings.Join(notificationSlackKinds, " and "), kind, strings.Join(notificationSlackKinds, ", "))
		}
	}
	if !d.NewValueKnown("subject") {
		return nil
	}
	subject := strings.TrimSpace(d.Get("subject").(string))
	switch {
	case sender == "slack" && subject != "":
		return fmt.Errorf("subject cannot be set on a Slack template: a Slack message has no subject. Remove subject, or set sender to \"email\"")
	case sender == "email" && subject == "":
		return fmt.Errorf("subject is required on an email template. Set subject, or set sender to \"slack\"")
	}
	return nil
}

func notificationTemplateCreateInput(d *schema.ResourceData) map[string]interface{} {
	input := map[string]interface{}{
		"title":  d.Get("title"),
		"kind":   d.Get("kind"),
		"sender": d.Get("sender"),
		"body":   d.Get("body"),
	}
	if description := d.Get("description").(string); description != "" {
		input["description"] = description
	}
	if subject := d.Get("subject").(string); subject != "" {
		input["subject"] = subject
	}
	return input
}

// notificationTemplateUpdateInput holds only what changed. Removing the description sends null,
// which clears it. A template that becomes a Slack one drops its subject on the server, so the
// subject removed with it is not sent.
func notificationTemplateUpdateInput(d *schema.ResourceData) map[string]interface{} {
	input := map[string]interface{}{"id": d.Id()}

	for _, name := range []string{"title", "kind", "sender", "body"} {
		if d.HasChange(name) {
			input[name] = d.Get(name)
		}
	}
	if d.HasChange("description") {
		if description := d.Get("description").(string); description != "" {
			input["description"] = description
		} else {
			input["description"] = nil
		}
	}
	if d.HasChange("subject") {
		if subject := d.Get("subject").(string); subject != "" {
			input["subject"] = subject
		} else if d.Get("sender").(string) != "slack" {
			input["subject"] = nil
		}
	}
	return input
}

func resourceTurbotNotificationTemplateCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
		return err
	}
	id, err := client.CreateNotificationTemplate(notificationTemplateCreateInput(d))
	if err != nil {
		return err
	}
	d.SetId(id)
	if d.Get("is_default").(bool) {
		if err := client.MakeNotificationTemplateDefault(id); err != nil {
			return err
		}
	}
	return readNewObject(d, meta, resourceTurbotNotificationTemplateRead)
}

func resourceTurbotNotificationTemplateRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	// On a server without templates, or with the preview off, a refresh says so in the provider's
	// words and leaves state as it was, never in GraphQL's.
	if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
		return err
	}
	template, err := client.ReadNotificationTemplate(d.Id())
	if err != nil {
		// Only an answer of null drops the template from state. A read that fails any other way
		// leaves state as it was.
		if apiClient.IsNotificationTemplateNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	setNotificationTemplateState(d, template)
	return nil
}

func setNotificationTemplateState(d *schema.ResourceData, template *apiClient.NotificationTemplate) {
	d.Set("title", notificationText(template.Title, d.Get("title").(string)))
	d.Set("description", notificationText(template.Description, d.Get("description").(string)))
	d.Set("kind", template.Kind)
	d.Set("sender", template.Sender)
	d.Set("is_default", template.IsDefault)
	// A caller who may not read templates is answered null for the subject and body. State keeps
	// what it had, rather than showing the text as removed.
	if template.Body == nil {
		return
	}
	d.Set("body", *template.Body)
	subject := ""
	if template.Subject != nil {
		subject = *template.Subject
	}
	d.Set("subject", subject)
}

func resourceTurbotNotificationTemplateUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
		return err
	}
	wasDefault, isDefault := d.GetChange("is_default")
	if wasDefault.(bool) && !isDefault.(bool) {
		// The shipped template takes over only while this one is still the default for its case.
		// It goes first, so a change of kind or sender in the same apply is not refused for
		// touching the default of a case.
		template, err := client.ReadNotificationTemplate(d.Id())
		if err != nil {
			return err
		}
		if template.IsDefault {
			if err := client.MakeNotificationTemplateDefault(apiClient.ShippedNotificationTemplateAka(template.Kind, template.Sender)); err != nil {
				return err
			}
		}
	}
	if input := notificationTemplateUpdateInput(d); len(input) > 1 {
		if err := client.UpdateNotificationTemplate(input); err != nil {
			return err
		}
	}
	if isDefault.(bool) && !wasDefault.(bool) {
		if err := client.MakeNotificationTemplateDefault(d.Id()); err != nil {
			return err
		}
	}
	return resourceTurbotNotificationTemplateRead(d, meta)
}

// The server refuses to delete the default of a case, so the shipped template is made the default
// first. When the delete is then refused, the template is made the default again, so a failed
// destroy changes nothing.
func resourceTurbotNotificationTemplateDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	template, err := client.ReadNotificationTemplate(d.Id())
	if err != nil {
		if apiClient.IsNotificationTemplateNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	restored := false
	if template.IsDefault && !template.Shipped {
		if err := client.MakeNotificationTemplateDefault(apiClient.ShippedNotificationTemplateAka(template.Kind, template.Sender)); err != nil {
			return err
		}
		restored = true
	}
	if err := client.DeleteNotificationTemplate(template.Id); err != nil {
		if restored {
			if again := client.MakeNotificationTemplateDefault(template.Id); again != nil {
				log.Printf("[WARN] notification template %s was left without the default after a refused delete: %s", template.Id, again)
			}
		}
		return err
	}
	d.SetId("")
	return nil
}

func resourceTurbotNotificationTemplateImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
		return nil, err
	}
	template, err := client.ReadNotificationTemplate(d.Id())
	if err != nil {
		if apiClient.IsNotificationTemplateNotFound(err) {
			return nil, fmt.Errorf("notification template %s not found", d.Id())
		}
		return nil, err
	}
	if template.Shipped {
		return nil, fmt.Errorf("notification template %s is shipped with Guardrails and is read-only, so it cannot be imported. Read it with the turbot_notification_template data source (id = %q), and copy its text into a new turbot_notification_template instead", template.Title, apiClient.ShippedNotificationTemplateAka(template.Kind, template.Sender))
	}
	d.SetId(template.Id)
	setNotificationTemplateState(d, template)
	return []*schema.ResourceData{d}, nil
}
