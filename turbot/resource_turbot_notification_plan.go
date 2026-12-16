package turbot

import (
	"fmt"
	"log"
	"reflect"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

const notificationPlanResourceName = "turbot_notification_plan"

var notificationPlanKinds = []string{"workspace", "guardrail"}

func notificationPlanSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"kind": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validateNotificationEnum(notificationPlanKinds...),
		},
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
		"rules": {
			Type:             schema.TypeString,
			Required:         true,
			ValidateFunc:     validateNotificationList,
			DiffSuppressFunc: suppressIfNotificationDataEqual,
		},
		"reminders": {
			Type:             schema.TypeString,
			Optional:         true,
			ValidateFunc:     validateNotificationList,
			DiffSuppressFunc: suppressIfNotificationDataEqual,
		},
		"is_default": {
			Type:     schema.TypeBool,
			Optional: true,
		},
		"akas": {
			Type:     schema.TypeList,
			Computed: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
		},
	}
}

func resourceTurbotNotificationPlan() *schema.Resource {
	return &schema.Resource{
		Create:        resourceTurbotNotificationPlanCreate,
		Read:          resourceTurbotNotificationPlanRead,
		Update:        resourceTurbotNotificationPlanUpdate,
		Delete:        resourceTurbotNotificationPlanDelete,
		CustomizeDiff: resourceTurbotNotificationPlanCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotNotificationPlanImport,
		},
		Schema: notificationPlanSchema(),
	}
}

// A plan's kind is set when it is made: the API's update has no kind. Changing it is refused at
// plan, never turned into a replacement, so a plan guardrails use is not destroyed by a typo.
func resourceTurbotNotificationPlanCustomizeDiff(d *schema.ResourceDiff, meta interface{}) error {
	if d.Id() != "" && d.NewValueKnown("kind") && d.HasChange("kind") {
		oldKind, newKind := d.GetChange("kind")
		return fmt.Errorf("kind cannot change from %q to %q. A plan's kind is set when it is made. Make a new `turbot_notification_plan` instead.", oldKind, newKind)
	}
	// With no client (a plan made without one) the checks pass, and apply makes them again.
	if client, ok := meta.(*apiClient.Client); ok && client != nil {
		return client.RequireNotificationPlans(notificationPlanResourceName)
	}
	return nil
}

func notificationPlanCreateInput(d *schema.ResourceData) (map[string]interface{}, error) {
	rules, err := notificationListInput("rules", d.Get("rules").(string))
	if err != nil {
		return nil, err
	}
	input := map[string]interface{}{
		"kind":  d.Get("kind"),
		"title": d.Get("title"),
		"rules": rules,
	}
	if description := d.Get("description").(string); description != "" {
		input["description"] = description
	}
	if text := d.Get("reminders").(string); text != "" {
		if input["reminders"], err = notificationListInput("reminders", text); err != nil {
			return nil, err
		}
	}
	return input, nil
}

// notificationPlanUpdateInput holds only what changed. Removing the description sends null, which
// clears it; removing reminders sends null, which puts the shipped schedule back. The kind is not
// here, the API's update has none, and neither is versionId.
func notificationPlanUpdateInput(d *schema.ResourceData) (map[string]interface{}, error) {
	input := map[string]interface{}{"id": d.Id()}

	if d.HasChange("title") {
		input["title"] = d.Get("title")
	}
	if d.HasChange("description") {
		if description := d.Get("description").(string); description != "" {
			input["description"] = description
		} else {
			input["description"] = nil
		}
	}
	if d.HasChange("rules") {
		rules, err := notificationListInput("rules", d.Get("rules").(string))
		if err != nil {
			return nil, err
		}
		input["rules"] = rules
	}
	if d.HasChange("reminders") {
		if text := d.Get("reminders").(string); text != "" {
			reminders, err := notificationListInput("reminders", text)
			if err != nil {
				return nil, err
			}
			input["reminders"] = reminders
		} else {
			input["reminders"] = nil
		}
	}
	return input, nil
}

func resourceTurbotNotificationPlanCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationPlans(notificationPlanResourceName); err != nil {
		return err
	}
	input, err := notificationPlanCreateInput(d)
	if err != nil {
		return err
	}
	id, err := client.CreateNotificationPlan(input)
	if err != nil {
		return err
	}
	d.SetId(id)
	if d.Get("is_default").(bool) {
		if err := client.MakeNotificationPlanDefault(id); err != nil {
			return err
		}
	}
	return readNewObject(d, meta, resourceTurbotNotificationPlanRead)
}

func resourceTurbotNotificationPlanRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	// On a server without plans, or with the preview off, a refresh says so in the provider's words
	// and leaves state as it was, never in GraphQL's.
	if err := client.RequireNotificationPlans(notificationPlanResourceName); err != nil {
		return err
	}
	plan, err := client.ReadNotificationPlan(d.Id())
	if err != nil {
		// Only an answer of null drops the plan from state. A read that fails any other way
		// leaves state as it was.
		if apiClient.IsNotificationPlanNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	return setNotificationPlanState(d, client, plan)
}

func setNotificationPlanState(d *schema.ResourceData, client *apiClient.Client, plan *apiClient.NotificationPlan) error {
	reminders, err := notificationPlanRemindersText(client, plan, d.Get("reminders").(string))
	if err != nil {
		return err
	}
	d.Set("kind", plan.Kind)
	d.Set("title", notificationText(plan.Title, d.Get("title").(string)))
	d.Set("description", notificationText(plan.Description, d.Get("description").(string)))
	d.Set("is_default", plan.IsDefault)
	d.Set("akas", plan.Akas)
	d.Set("rules", notificationDataText(plan.Rules, d.Get("rules").(string)))
	return d.Set("reminders", reminders)
}

// notificationPlanRemindersText is the reminders a read keeps in state. A plan whose reminders are
// the shipped schedule reads as having none, which is what a configuration that leaves reminders
// out describes, unless the configuration spells the same schedule out.
func notificationPlanRemindersText(client *apiClient.Client, plan *apiClient.NotificationPlan, prior string) (string, error) {
	if plan.Reminders == nil {
		return "", nil
	}
	if list, ok := plan.Reminders.([]interface{}); ok && len(list) > 0 && !plan.BuiltIn {
		shipped, err := client.ReadNotificationPlan(apiClient.BuiltInNotificationPlanAka(plan.Kind))
		switch {
		case err == nil:
			if reflect.DeepEqual(shipped.Reminders, plan.Reminders) {
				if prior != "" && notificationDataEqual(prior, notificationDataText(plan.Reminders, "")) {
					return prior, nil
				}
				return "", nil
			}
		case !apiClient.IsNotificationPlanNotFound(err):
			return "", err
		}
	}
	return notificationDataText(plan.Reminders, prior), nil
}

func resourceTurbotNotificationPlanUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationPlans(notificationPlanResourceName); err != nil {
		return err
	}
	input, err := notificationPlanUpdateInput(d)
	if err != nil {
		return err
	}
	wasDefault, isDefault := d.GetChange("is_default")
	if len(input) > 1 {
		if err := client.UpdateNotificationPlan(input); err != nil {
			return err
		}
	}
	switch {
	case isDefault.(bool) && !wasDefault.(bool):
		if err := client.MakeNotificationPlanDefault(d.Id()); err != nil {
			return err
		}
	case wasDefault.(bool) && !isDefault.(bool):
		// The built-in plan takes over only while this one is still the default: another plan may
		// have been made the default since, and that choice stands.
		plan, err := client.ReadNotificationPlan(d.Id())
		if err != nil {
			return err
		}
		if plan.IsDefault {
			if err := client.MakeNotificationPlanDefault(apiClient.BuiltInNotificationPlanAka(plan.Kind)); err != nil {
				return err
			}
		}
	}
	return resourceTurbotNotificationPlanRead(d, meta)
}

// The server refuses to delete the default of its kind, so the built-in plan is made the default
// first. When the delete is then refused (a guardrail or exemption uses the plan), the plan is made
// the default again, so a failed destroy changes nothing.
func resourceTurbotNotificationPlanDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	plan, err := client.ReadNotificationPlan(d.Id())
	if err != nil {
		if apiClient.IsNotificationPlanNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	restored := false
	if plan.IsDefault && !plan.BuiltIn {
		if err := client.MakeNotificationPlanDefault(apiClient.BuiltInNotificationPlanAka(plan.Kind)); err != nil {
			return err
		}
		restored = true
	}
	if err := client.DeleteNotificationPlan(plan.Id); err != nil {
		if restored {
			if again := client.MakeNotificationPlanDefault(plan.Id); again != nil {
				log.Printf("[WARN] notification plan %s was left without the default after a refused delete: %s", plan.Id, again)
			}
		}
		return err
	}
	d.SetId("")
	return nil
}

func resourceTurbotNotificationPlanImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationPlans(notificationPlanResourceName); err != nil {
		return nil, err
	}
	plan, err := client.ReadNotificationPlan(d.Id())
	if err != nil {
		if apiClient.IsNotificationPlanNotFound(err) {
			return nil, fmt.Errorf("notification plan %s not found", d.Id())
		}
		return nil, err
	}
	if plan.BuiltIn {
		return nil, fmt.Errorf("notification plan %s is built in, and built-in plans are never changed or deleted, so it cannot be imported. Read it with the turbot_notification_plan data source (id = %q) instead", plan.Title, apiClient.BuiltInNotificationPlanAka(plan.Kind))
	}
	d.SetId(plan.Id)
	if err := setNotificationPlanState(d, client, plan); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}
