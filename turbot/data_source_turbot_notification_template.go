package turbot

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

func notificationTrim(text string) string {
	return strings.TrimSpace(text)
}

func dataSourceTurbotNotificationTemplate() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceTurbotNotificationTemplateRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"title", "kind", "sender"},
			},
			"title": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"id"},
			},
			"kind": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"id"},
				ValidateFunc:  validateNotificationEnum(notificationTemplateKinds...),
			},
			"sender": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"id"},
				ValidateFunc:  validateNotificationEnum(notificationTemplateSenders...),
			},
			"description": {Type: schema.TypeString, Computed: true},
			"subject":     {Type: schema.TypeString, Computed: true},
			"body":        {Type: schema.TypeString, Computed: true},
			"is_default":  {Type: schema.TypeBool, Computed: true},
			"shipped":     {Type: schema.TypeBool, Computed: true},
			"akas": {
				Type:     schema.TypeList,
				Computed: true,
				Elem:     &schema.Schema{Type: schema.TypeString},
			},
		},
	}
}

func dataSourceTurbotNotificationTemplateRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationTemplates(notificationTemplateResourceName); err != nil {
		return err
	}
	id, title := d.Get("id").(string), d.Get("title").(string)
	var template *apiClient.NotificationTemplate
	switch {
	case id != "":
		var err error
		if template, err = client.ReadNotificationTemplate(id); err != nil {
			if apiClient.IsNotificationTemplateNotFound(err) {
				return fmt.Errorf("0 notification templates matched the id or aka %q", id)
			}
			return err
		}
	case title != "":
		kind, sender := d.Get("kind").(string), d.Get("sender").(string)
		templates, err := client.ListNotificationTemplates()
		if err != nil {
			return err
		}
		var matches []*apiClient.NotificationTemplate
		for i := range templates {
			candidate := &templates[i]
			if candidate.Title == notificationTrim(title) && (kind == "" || candidate.Kind == kind) && (sender == "" || candidate.Sender == sender) {
				matches = append(matches, candidate)
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("%d notification templates matched the title %q%s. A title must match exactly one template: use id, or kind and sender, to choose one", len(matches), title, notificationTemplateNarrowing(kind, sender))
		}
		template = matches[0]
	default:
		return fmt.Errorf("set id (an id or an aka) or title to say which notification template to read")
	}

	d.SetId(template.Id)
	d.Set("title", template.Title)
	d.Set("description", template.Description)
	d.Set("kind", template.Kind)
	d.Set("sender", template.Sender)
	d.Set("is_default", template.IsDefault)
	d.Set("shipped", template.Shipped)
	d.Set("akas", template.Akas)
	// Null for a caller who may not read templates.
	subject, body := "", ""
	if template.Subject != nil {
		subject = *template.Subject
	}
	if template.Body != nil {
		body = *template.Body
	}
	d.Set("subject", subject)
	d.Set("body", body)
	return nil
}

func notificationTemplateNarrowing(kind, sender string) string {
	var parts []string
	if kind != "" {
		parts = append(parts, "kind "+kind)
	}
	if sender != "" {
		parts = append(parts, "sender "+sender)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}
