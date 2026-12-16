package turbot

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

const exemptionResourceName = "turbot_exemption"

// exemptionNotificationPlanUser is how the plan checks name notification_plan_id when they refuse it.
const exemptionNotificationPlanUser = "notification_plan_id on " + exemptionResourceName

// The effects an exemption takes, as the API's ExemptionEffect enum spells them. The API reads them
// back in lower case with spaces: `check`, `mute` and `enforce if new`.
var exemptionEffects = []string{"CHECK", "MUTE", "ENFORCE_IF_NEW"}

const exemptionNoGuardrailsMessage = "guardrails needs at least one guardrail. To remove the exemption, destroy it."

func resourceTurbotExemption() *schema.Resource {
	return &schema.Resource{
		Create:        resourceTurbotExemptionCreate,
		Read:          resourceTurbotExemptionRead,
		Update:        resourceTurbotExemptionUpdate,
		Delete:        resourceTurbotExemptionDelete,
		CustomizeDiff: resourceTurbotExemptionCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotExemptionImport,
		},
		// Every argument updates in place: nothing is set at create only.
		Schema: map[string]*schema.Schema{
			// Required in effect: an empty or missing set is refused at plan with a message that says to
			// destroy the exemption, which a Required set cannot give.
			"guardrails": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem:     &schema.Schema{Type: schema.TypeString},
			},
			"effect": {
				Type:         schema.TypeString,
				Required:     true,
				ValidateFunc: validateNotificationEnum(exemptionEffects...),
			},
			"reason": {
				Type:             schema.TypeString,
				Required:         true,
				ValidateFunc:     validateExemptionReason,
				DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
			},
			// One of resource_filter and resource_filter_id, checked at plan.
			"resource_filter": {
				Type:             schema.TypeString,
				Optional:         true,
				DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
			},
			"resource_filter_id": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"expires": {
				Type:             schema.TypeString,
				Optional:         true,
				ValidateFunc:     validateExemptionExpires,
				DiffSuppressFunc: suppressIfSameExemptionExpiry,
			},
			// Left out at create, Guardrails uses the reason as the title. Removing it later keeps the
			// title the exemption has.
			"title": {
				Type:             schema.TypeString,
				Optional:         true,
				Computed:         true,
				DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
			},
			"description": {
				Type:             schema.TypeString,
				Optional:         true,
				DiffSuppressFunc: suppressIfNotificationTextTrimmedEqual,
			},
			"akas": {
				Type:             schema.TypeList,
				Optional:         true,
				Elem:             &schema.Schema{Type: schema.TypeString},
				DiffSuppressFunc: suppressIfAkaRemoved(),
			},
			"tags": {
				Type:     schema.TypeMap,
				Optional: true,
			},
			// A guardrail plan's id, or the built-in guardrail plan's aka. Left out or removed, the
			// exemption uses the default guardrail plan.
			"notification_plan_id": {
				Type:     schema.TypeString,
				Optional: true,
			},
		},
	}
}

func validateExemptionReason(value interface{}, key string) ([]string, []error) {
	if strings.TrimSpace(value.(string)) == "" {
		return nil, []error{fmt.Errorf("%s cannot be blank: say why the exemption exists", key)}
	}
	return nil, nil
}

// parseExemptionExpiry reads an ISO 8601 date (midnight UTC, as the server stores it) or a date and
// time. A time with no zone is read as UTC.
func parseExemptionExpiry(text string) (time.Time, error) {
	text = strings.TrimSpace(text)
	if instant, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return instant, nil
	}
	if instant, err := time.Parse("2006-01-02T15:04:05.999999999", text); err == nil {
		return instant, nil
	}
	if day, err := time.Parse("2006-01-02", text); err == nil {
		return day, nil
	}
	return time.Time{}, fmt.Errorf("must be an ISO 8601 date, such as 2027-03-31, or a date and time, such as 2027-03-31T17:00:00Z, got %q", text)
}

func validateExemptionExpires(value interface{}, key string) ([]string, []error) {
	if _, err := parseExemptionExpiry(value.(string)); err != nil {
		return nil, []error{fmt.Errorf("%s %s", key, err)}
	}
	return nil, nil
}

func sameExemptionExpiry(a, b string) bool {
	if a == b {
		return true
	}
	left, err := parseExemptionExpiry(a)
	if err != nil {
		return false
	}
	right, err := parseExemptionExpiry(b)
	return err == nil && left.Equal(right)
}

// An expiry written as a date, or in another zone, is no change when the server holds the same instant.
func suppressIfSameExemptionExpiry(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && new != "" && sameExemptionExpiry(old, new)
}

// exemptionExpiresText is the expiry a read keeps in state: the prior value when it is the same
// instant as the server's.
func exemptionExpiresText(server, prior string) string {
	if server == "" {
		return ""
	}
	if prior != "" && sameExemptionExpiry(prior, server) {
		return prior
	}
	return server
}

// exemptionEffect maps an effect as the API reads it back (`enforce if new`) to the enum the
// configuration uses (`ENFORCE_IF_NEW`).
func exemptionEffect(server string) string {
	return strings.ToUpper(strings.Join(strings.Fields(server), "_"))
}

// exemptionFilterError is the plan's and the apply's refusal of both filters, or neither.
func exemptionFilterError(both bool) error {
	if both {
		return fmt.Errorf("set resource_filter or resource_filter_id, not both: an exemption has one resource filter, as text or as a Resource typed filter")
	}
	return fmt.Errorf("set resource_filter or resource_filter_id: an exemption needs a resource filter, as text or as a Resource typed filter")
}

func resourceTurbotExemptionCustomizeDiff(d *schema.ResourceDiff, meta interface{}) error {
	// A value not yet known (the id of a typed filter made in the same apply) counts as set.
	hasFilter := !d.NewValueKnown("resource_filter") || strings.TrimSpace(d.Get("resource_filter").(string)) != ""
	hasFilterId := !d.NewValueKnown("resource_filter_id") || d.Get("resource_filter_id").(string) != ""
	if hasFilter && hasFilterId {
		return exemptionFilterError(true)
	}
	if !hasFilter && !hasFilterId {
		return exemptionFilterError(false)
	}
	if exemptionGuardrailsKnown(d) && exemptionGuardrailSet(d.Get("guardrails")).Len() == 0 {
		return errors.New(exemptionNoGuardrailsMessage)
	}
	// Only an exemption that names a plan needs a server with plans and the preview on, so one without
	// works on Guardrails 5.61. With no client (a plan made without one) the check passes, and apply
	// makes it again.
	if !d.NewValueKnown("notification_plan_id") || d.Get("notification_plan_id").(string) != "" {
		if client, ok := meta.(*apiClient.Client); ok && client != nil {
			return client.RequireNotificationPlans(exemptionNotificationPlanUser)
		}
	}
	return nil
}

// exemptionGuardrailsKnown is whether the plan knows every guardrail the exemption names. A set that
// holds an id not yet known (`turbot_guardrail.one.id`, made in the same apply), or is itself not yet
// known, has its count marked unknown, while reading the set gives it as known and empty: the plan
// cannot tell it apart from no guardrails, so it is left to the apply, which checks again.
func exemptionGuardrailsKnown(d *schema.ResourceDiff) bool {
	return d.NewValueKnown("guardrails") && d.NewValueKnown("guardrails.#")
}

func exemptionGuardrailSet(value interface{}) *schema.Set {
	if set, ok := value.(*schema.Set); ok && set != nil {
		return set
	}
	return schema.NewSet(schema.HashString, nil)
}

// exemptionGuardrailList is the configured guardrails, sorted, so the same set always makes the same
// request.
func exemptionGuardrailList(value interface{}) []interface{} {
	var ids []string
	for _, item := range exemptionGuardrailSet(value).List() {
		ids = append(ids, item.(string))
	}
	sort.Strings(ids)
	return notificationStringList(ids)
}

// checkExemptionAtApply makes the plan's checks again, for a plan made without a client or with
// values that were not known then.
func checkExemptionAtApply(d *schema.ResourceData, client *apiClient.Client) error {
	filter := strings.TrimSpace(d.Get("resource_filter").(string))
	filterId := d.Get("resource_filter_id").(string)
	if filter != "" && filterId != "" {
		return exemptionFilterError(true)
	}
	if filter == "" && filterId == "" {
		return exemptionFilterError(false)
	}
	if exemptionGuardrailSet(d.Get("guardrails")).Len() == 0 {
		return errors.New(exemptionNoGuardrailsMessage)
	}
	if d.Get("notification_plan_id").(string) != "" {
		return client.RequireNotificationPlans(exemptionNotificationPlanUser)
	}
	return nil
}

func exemptionCreateInput(d *schema.ResourceData) map[string]interface{} {
	input := map[string]interface{}{
		"effect":     d.Get("effect"),
		"reason":     d.Get("reason"),
		"guardrails": exemptionGuardrailList(d.Get("guardrails")),
	}
	if filterId := d.Get("resource_filter_id").(string); filterId != "" {
		input["resourceFilterId"] = filterId
	} else {
		input["resourceFilter"] = d.Get("resource_filter")
	}
	// notificationPlanId is sent only when it is set: Guardrails 5.61's input has no such field.
	for terraformName, turbotName := range map[string]string{
		"expires":              "expires",
		"title":                "title",
		"description":          "description",
		"notification_plan_id": "notificationPlanId",
	} {
		if value := d.Get(terraformName).(string); value != "" {
			input[turbotName] = value
		}
	}
	if akas := d.Get("akas").([]interface{}); len(akas) > 0 {
		input["akas"] = akas
	}
	if tags := d.Get("tags").(map[string]interface{}); len(tags) > 0 {
		input["tags"] = tags
	}
	return input
}

// exemptionUpdateInput holds only what changed. A filter passed replaces the filter and clears the
// other kind. Guardrails and akas passed replace the set; tags are merged, so a removed tag is sent
// as null. A removed expiry, description or plan is sent as null, which makes the exemption
// permanent, clears the description, or goes back to the default guardrail plan.
func exemptionUpdateInput(d *schema.ResourceData) map[string]interface{} {
	input := map[string]interface{}{"id": d.Id()}

	for _, name := range []string{"effect", "reason"} {
		if d.HasChange(name) {
			input[name] = d.Get(name)
		}
	}
	if d.HasChange("title") {
		if title := d.Get("title").(string); title != "" {
			input["title"] = title
		}
	}
	for terraformName, turbotName := range map[string]string{
		"expires":              "expires",
		"description":          "description",
		"notification_plan_id": "notificationPlanId",
	} {
		if !d.HasChange(terraformName) {
			continue
		}
		if value := d.Get(terraformName).(string); value != "" {
			input[turbotName] = value
		} else {
			input[turbotName] = nil
		}
	}
	if d.HasChange("resource_filter") || d.HasChange("resource_filter_id") {
		if filterId := d.Get("resource_filter_id").(string); filterId != "" {
			input["resourceFilterId"] = filterId
		} else {
			input["resourceFilter"] = d.Get("resource_filter")
		}
	}
	if d.HasChange("guardrails") {
		input["guardrails"] = exemptionGuardrailList(d.Get("guardrails"))
	}
	if d.HasChange("akas") {
		akas := d.Get("akas").([]interface{})
		if akas == nil {
			akas = []interface{}{}
		}
		input["akas"] = akas
	}
	if d.HasChange("tags") {
		if tags := mergedTagsUpdate(d); len(tags) > 0 {
			input["tags"] = tags
		}
	}
	return input
}

func resourceTurbotExemptionCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := checkExemptionAtApply(d, client); err != nil {
		return err
	}
	id, err := client.CreateExemption(exemptionCreateInput(d))
	if err != nil {
		return err
	}
	d.SetId(id)
	return readNewObject(d, meta, resourceTurbotExemptionRead)
}

func resourceTurbotExemptionRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	exemption, err := client.ReadExemption(d.Id())
	if err != nil {
		// Only an answer of null drops the exemption from state, so the next plan makes it again. A
		// read that fails any other way leaves state as it was.
		if apiClient.IsExemptionNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	return setExemptionState(d, client, exemption)
}

func setExemptionState(d *schema.ResourceData, client *apiClient.Client, exemption *apiClient.Exemption) error {
	// With a typed filter the server keeps a copy of that filter's text in resourceFilter. The
	// configuration names the filter by id and leaves resource_filter out, so it reads as left out.
	filter := ""
	if exemption.ResourceFilterId == "" {
		filter = notificationText(exemption.ResourceFilter, d.Get("resource_filter").(string))
	}
	d.Set("resource_filter", filter)
	d.Set("resource_filter_id", exemption.ResourceFilterId)
	d.Set("effect", exemptionEffect(exemption.Effect))
	d.Set("reason", notificationText(exemption.Reason, d.Get("reason").(string)))
	d.Set("title", notificationText(exemption.Title, d.Get("title").(string)))
	d.Set("description", notificationText(exemption.Description, d.Get("description").(string)))
	d.Set("expires", exemptionExpiresText(exemption.Expires, d.Get("expires").(string)))
	d.Set("notification_plan_id", exemptionNotificationPlanText(client, exemption.NotificationPlanId(), d.Get("notification_plan_id").(string)))
	d.Set("akas", exemption.Turbot.Akas)
	d.Set("tags", exemption.Turbot.Tags)
	return d.Set("guardrails", notificationStringList(exemption.GuardrailIds))
}

// exemptionNotificationPlanText is the plan a read keeps in state. The server holds the plan's id, so
// a configuration that names the plan by its aka keeps the aka while it names the same plan. The aka is
// looked up only when the two differ; when the lookup fails, the server's id is kept, and the next
// plan shows the difference.
func exemptionNotificationPlanText(client *apiClient.Client, server, prior string) string {
	if prior == "" || server == "" || prior == server {
		return server
	}
	plan, err := client.ReadNotificationPlan(prior)
	if err != nil {
		if !apiClient.IsNotificationPlanNotFound(err) {
			log.Printf("[WARN] could not look up notification plan %s to compare it with the exemption's %s: %s", prior, server, err)
		}
		return server
	}
	if plan.Id == server {
		return prior
	}
	return server
}

func resourceTurbotExemptionUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := checkExemptionAtApply(d, client); err != nil {
		return err
	}
	if input := exemptionUpdateInput(d); len(input) > 1 {
		if err := client.UpdateExemption(input); err != nil {
			return err
		}
	}
	return resourceTurbotExemptionRead(d, meta)
}

// Deleting an exemption changes no guardrail. One that is already gone counts as deleted.
func resourceTurbotExemptionDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.DeleteExemption(d.Id()); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func resourceTurbotExemptionImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	client := meta.(*apiClient.Client)

	exemption, err := client.ReadExemption(d.Id())
	if err != nil {
		if apiClient.IsExemptionNotFound(err) {
			return nil, fmt.Errorf("exemption %s not found", d.Id())
		}
		return nil, err
	}
	d.SetId(exemption.Turbot.Id)
	if err := setExemptionState(d, client, exemption); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}
