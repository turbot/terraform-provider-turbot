package turbot

import (
	"fmt"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

func dataSourceTurbotNotificationPlan() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceTurbotNotificationPlanRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"title"},
			},
			"title": {
				Type:          schema.TypeString,
				Optional:      true,
				Computed:      true,
				ConflictsWith: []string{"id"},
			},
			"kind":        {Type: schema.TypeString, Computed: true},
			"description": {Type: schema.TypeString, Computed: true},
			"is_default":  {Type: schema.TypeBool, Computed: true},
			"built_in":    {Type: schema.TypeBool, Computed: true},
			"akas": {
				Type:     schema.TypeList,
				Computed: true,
				Elem:     &schema.Schema{Type: schema.TypeString},
			},
			"rules":     {Type: schema.TypeString, Computed: true},
			"reminders": {Type: schema.TypeString, Computed: true},
		},
	}
}

func dataSourceTurbotNotificationPlanRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.RequireNotificationPlans(notificationPlanResourceName); err != nil {
		return err
	}
	id, title := d.Get("id").(string), d.Get("title").(string)
	var plan *apiClient.NotificationPlan
	switch {
	case id != "" && title != "":
		return fmt.Errorf("set id or title, not both")
	case id != "":
		var err error
		if plan, err = client.ReadNotificationPlan(id); err != nil {
			if apiClient.IsNotificationPlanNotFound(err) {
				return fmt.Errorf("0 notification plans matched the id or aka %q", id)
			}
			return err
		}
	case title != "":
		plans, err := client.ListNotificationPlans()
		if err != nil {
			return err
		}
		var matches []*apiClient.NotificationPlan
		for i := range plans {
			if plans[i].Title == notificationTrim(title) {
				matches = append(matches, &plans[i])
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("%d notification plans matched the title %q. A title must match exactly one plan: use id to choose one", len(matches), title)
		}
		plan = matches[0]
	default:
		return fmt.Errorf("set id (an id or an aka) or title to say which notification plan to read")
	}

	d.SetId(plan.Id)
	d.Set("title", plan.Title)
	d.Set("kind", plan.Kind)
	d.Set("description", plan.Description)
	d.Set("is_default", plan.IsDefault)
	d.Set("built_in", plan.BuiltIn)
	d.Set("akas", plan.Akas)
	d.Set("rules", notificationDataText(plan.Rules, ""))
	d.Set("reminders", notificationDataText(plan.Reminders, ""))
	return nil
}
