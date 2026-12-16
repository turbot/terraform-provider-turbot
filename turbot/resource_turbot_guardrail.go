package turbot

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/helpers"
)

func guardrailValueSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"value": {
			Type:             schema.TypeString,
			Optional:         true,
			DiffSuppressFunc: suppressIfYamlEquivalent,
		},
		"template": {
			Type:     schema.TypeString,
			Optional: true,
		},
		"template_input": {
			Type:             schema.TypeString,
			Optional:         true,
			DiffSuppressFunc: suppressIfTemplateInputEquivalent,
		},
	}
}

func guardrailSettingSchema() *schema.Resource {
	fields := guardrailValueSchema()
	fields["type"] = &schema.Schema{
		Type:     schema.TypeString,
		Required: true,
	}
	return &schema.Resource{Schema: fields}
}

// The Guardrails API takes at most this many resource types on one guardrail.
const guardrailMaxResourceTypes = 100

func validateGuardrailResourceType(value interface{}, key string) ([]string, []error) {
	if uri, _ := value.(string); strings.TrimSpace(uri) == "" {
		return nil, []error{fmt.Errorf("%s: a resource type URI cannot be empty", key)}
	}
	return nil, nil
}

// validateGuardrailSeverity accepts the five levels of the Guardrails GuardrailSeverity enum, in
// capitals as the API writes them.
func validateGuardrailSeverity(value interface{}, key string) ([]string, []error) {
	severity, _ := value.(string)
	for _, level := range apiClient.GuardrailSeverities {
		if severity == level {
			return nil, nil
		}
	}
	return nil, []error{fmt.Errorf("%q must be one of %s, got %q", key, strings.Join(apiClient.GuardrailSeverities, ", "), severity)}
}

func resourceTurbotGuardrail() *schema.Resource {
	return &schema.Resource{
		Create:        resourceTurbotGuardrailCreate,
		Read:          resourceTurbotGuardrailRead,
		Update:        resourceTurbotGuardrailUpdate,
		Delete:        resourceTurbotGuardrailDelete,
		CustomizeDiff: resourceTurbotGuardrailCustomizeDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotGuardrailImport,
		},
		Schema: map[string]*schema.Schema{
			"type": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"title": {
				Type:     schema.TypeString,
				Required: true,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"akas": {
				Type:     schema.TypeList,
				Optional: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
				DiffSuppressFunc: suppressIfAkaRemoved(),
			},
			"tags": {
				Type:     schema.TypeMap,
				Optional: true,
			},
			"mode": {
				Type:     schema.TypeString,
				Required: true,
			},
			"grace_period": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"action": {
				Type:     schema.TypeList,
				Optional: true,
				MaxItems: 1,
				Elem:     &schema.Resource{Schema: guardrailValueSchema()},
			},
			"account_filter": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"account_filter_id"},
			},
			"account_filter_id": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"account_filter"},
			},
			"resource_filter": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"resource_filter_id"},
			},
			"resource_filter_id": {
				Type:          schema.TypeString,
				Optional:      true,
				ConflictsWith: []string{"resource_filter"},
			},
			"resource_types": {
				Type:     schema.TypeSet,
				Optional: true,
				MaxItems: guardrailMaxResourceTypes,
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					ValidateFunc: validateGuardrailResourceType,
				},
			},
			"severity": {
				Type:         schema.TypeString,
				Optional:     true,
				ValidateFunc: validateGuardrailSeverity,
			},
			"notification_plan_id": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"setting": {
				Type:     schema.TypeSet,
				Optional: true,
				Elem:     guardrailSettingSchema(),
			},
		},
	}
}

func resourceTurbotGuardrailCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := requireResourceTypesSupport(d, client); err != nil {
		return err
	}
	if err := requireSeverityAndPlanSupport(d, client, true); err != nil {
		return err
	}
	guardrailType, err := client.ReadGuardrailType(d.Get("type").(string))
	if err != nil {
		return err
	}
	input, err := guardrailCreateInput(d, guardrailType)
	if err != nil {
		return err
	}

	id, err := client.CreateGuardrail(input)
	if err != nil {
		return err
	}
	d.SetId(id)
	return readNewObject(d, meta, resourceTurbotGuardrailRead)
}

func resourceTurbotGuardrailRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	guardrail, err := client.ReadGuardrail(d.Id())
	if err != nil {
		if apiClient.IsGuardrailNotFound(err) {
			d.SetId("")
			return nil
		}
		return err
	}
	if err := setGuardrailState(d, guardrail); err != nil {
		return err
	}
	return d.Set("notification_plan_id", guardrailNotificationPlanState(d, client, guardrail.NotificationPlanId()))
}

// guardrailNotificationPlanState is the value the state holds for the chosen plan. The server may
// name the plan by its id where the configuration named it by an aka, such as the built-in guardrail
// plan's, so a plan the state holds that is the same plan the server holds is kept as it was
// written. It asks the server only when the two differ, and a plan it cannot read is not kept.
func guardrailNotificationPlanState(d *schema.ResourceData, client *apiClient.Client, serverPlan string) string {
	prior, _ := d.Get("notification_plan_id").(string)
	if prior == "" || serverPlan == "" || prior == serverPlan {
		return serverPlan
	}
	plan, err := client.ReadNotificationPlan(prior)
	if err != nil {
		return serverPlan
	}
	if plan.Id == serverPlan {
		return prior
	}
	for _, aka := range plan.Akas {
		if aka == serverPlan {
			return prior
		}
	}
	return serverPlan
}

func resourceTurbotGuardrailUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if d.HasChange("resource_types") {
		if err := requireResourceTypesSupport(d, client); err != nil {
			return err
		}
	}
	if err := requireSeverityAndPlanSupport(d, client, false); err != nil {
		return err
	}
	var guardrailType *apiClient.GuardrailType
	if d.HasChange("setting") {
		var err error
		if guardrailType, err = client.ReadGuardrailType(d.Get("type").(string)); err != nil {
			return err
		}
	}
	input, err := guardrailUpdateInput(d, guardrailType)
	if err != nil {
		return err
	}

	if len(input) > 1 {
		if err := client.UpdateGuardrail(input); err != nil {
			return err
		}
	}
	return resourceTurbotGuardrailRead(d, meta)
}

func resourceTurbotGuardrailDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	if err := client.DeleteGuardrail(d.Id()); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func resourceTurbotGuardrailImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if err := resourceTurbotGuardrailRead(d, meta); err != nil {
		return nil, err
	}
	if d.Id() == "" {
		return nil, fmt.Errorf("guardrail not found")
	}
	return []*schema.ResourceData{d}, nil
}

// A guardrail holds one value per setting type, so a type given in two blocks is rejected. On update
// the API ignores an empty or null account filter and an omitted action, so neither can be removed
// from an existing guardrail; a plan that removes one would never converge.
func resourceTurbotGuardrailCustomizeDiff(d *schema.ResourceDiff, meta interface{}) error {
	if settings, ok := d.Get("setting").(*schema.Set); ok {
		seen := map[string]bool{}
		for _, element := range settings.List() {
			name, _ := element.(map[string]interface{})["type"].(string)
			if seen[name] {
				return fmt.Errorf("setting %q is set more than once", name)
			}
			seen[name] = true
		}
	}
	if err := checkResourceTypesSupport(d, meta); err != nil {
		return err
	}
	if err := checkSeverityAndPlanSupport(d, meta); err != nil {
		return err
	}
	if d.Id() == "" {
		return nil
	}

	oldAction, newAction := d.GetChange("action")
	if len(oldAction.([]interface{})) > 0 && len(newAction.([]interface{})) == 0 {
		return fmt.Errorf("the action block cannot be removed from a guardrail: the Guardrails API keeps a guardrail's action once set. Set the action you want, or replace the guardrail")
	}

	if !d.NewValueKnown("account_filter") || !d.NewValueKnown("account_filter_id") {
		return nil
	}
	oldFilter, newFilter := d.GetChange("account_filter")
	oldFilterId, newFilterId := d.GetChange("account_filter_id")
	if newFilter.(string) != "" || newFilterId.(string) != "" {
		return nil
	}
	for _, removed := range []struct{ name, old string }{{"account_filter", oldFilter.(string)}, {"account_filter_id", oldFilterId.(string)}} {
		if removed.old != "" {
			return fmt.Errorf("%s cannot be removed from a guardrail: the Guardrails API cannot clear account targeting. Set account_filter or account_filter_id, or replace the guardrail", removed.name)
		}
	}
	return nil
}

// resourceTypesError is what a plan or apply says on a server that cannot limit a guardrail to
// resource types.
func resourceTypesError() error {
	return fmt.Errorf("resource_types is not supported: this Guardrails server's API cannot limit a guardrail to chosen resource types (it needs a newer Guardrails). Remove resource_types, and the guardrail covers every type its guardrail type covers")
}

// checkResourceTypesSupport refuses resource_types at plan on a server whose API has none. It asks
// the server only when the argument is set, so a configuration without it makes no extra request
// and plans as before. An argument whose value is not yet known counts as set. With no client (a
// plan made without one) it passes, and apply checks again.
func checkResourceTypesSupport(d *schema.ResourceDiff, meta interface{}) error {
	client, ok := meta.(*apiClient.Client)
	if !ok || client == nil {
		return nil
	}
	if d.NewValueKnown("resource_types") && resourceTypesSet(d.Get("resource_types")).Len() == 0 {
		return nil
	}
	supported, err := client.GuardrailSupportsResourceTypes()
	if err != nil {
		return err
	}
	if !supported {
		return resourceTypesError()
	}
	return nil
}

// requireResourceTypesSupport is the same refusal at apply, for a guardrail that is made or has its
// resource types changed. An empty set needs no check: it means every type, and a server without
// resource types holds nothing else, so a change to empty can only come from a server that has them.
func requireResourceTypesSupport(d *schema.ResourceData, client *apiClient.Client) error {
	if resourceTypesSet(d.Get("resource_types")).Len() == 0 {
		return nil
	}
	supported, err := client.GuardrailSupportsResourceTypes()
	if err != nil {
		return err
	}
	if !supported {
		return resourceTypesError()
	}
	return nil
}

// checkSeverityAndPlanSupport refuses severity and notification_plan_id at plan on a server that
// cannot take them, and notification_plan_id with the Notifications preview off. It asks the server
// only about an argument that is set, so a configuration with neither makes no extra request and
// plans as before. An argument whose value is not yet known counts as set. With no client it
// passes, and apply checks again.
func checkSeverityAndPlanSupport(d *schema.ResourceDiff, meta interface{}) error {
	client, ok := meta.(*apiClient.Client)
	if !ok || client == nil {
		return nil
	}
	isSet := func(key string) bool {
		return !d.NewValueKnown(key) || d.Get(key).(string) != ""
	}
	if isSet("severity") {
		if err := client.RequireGuardrailSeverity(); err != nil {
			return err
		}
	}
	if isSet("notification_plan_id") {
		if err := client.RequireGuardrailNotificationPlan(); err != nil {
			return err
		}
	}
	return nil
}

// requireSeverityAndPlanSupport is the same refusal at apply, for a guardrail that is made with one
// of them or has it set to a value. Removing one needs no check: a guardrail that has it came from a
// server that has it.
func requireSeverityAndPlanSupport(d *schema.ResourceData, client *apiClient.Client, creating bool) error {
	wanted := func(key string) bool {
		return d.Get(key).(string) != "" && (creating || d.HasChange(key))
	}
	if wanted("severity") {
		if err := client.RequireGuardrailSeverity(); err != nil {
			return err
		}
	}
	if wanted("notification_plan_id") {
		if err := client.RequireGuardrailNotificationPlan(); err != nil {
			return err
		}
	}
	return nil
}

func resourceTypesSet(value interface{}) *schema.Set {
	if set, ok := value.(*schema.Set); ok && set != nil {
		return set
	}
	return schema.NewSet(schema.HashString, nil)
}

// guardrailResourceTypeList is the configured resource types, sorted, so the same set always makes
// the same request.
func guardrailResourceTypeList(value interface{}) []interface{} {
	var types []string
	for _, item := range resourceTypesSet(value).List() {
		types = append(types, item.(string))
	}
	sort.Strings(types)
	list := make([]interface{}, 0, len(types))
	for _, uri := range types {
		list = append(list, uri)
	}
	return list
}

func guardrailCreateInput(d *schema.ResourceData, guardrailType *apiClient.GuardrailType) (map[string]interface{}, error) {
	input := map[string]interface{}{
		"type":  d.Get("type"),
		"title": d.Get("title"),
		"mode":  map[string]interface{}{"value": d.Get("mode")},
	}
	for terraformName, turbotName := range map[string]string{
		"description":        "description",
		"grace_period":       "gracePeriod",
		"account_filter":     "accountFilter",
		"account_filter_id":  "accountFilterId",
		"resource_filter":    "resourceFilter",
		"resource_filter_id": "resourceFilterId",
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
	if types := guardrailResourceTypeList(d.Get("resource_types")); len(types) > 0 {
		input["resourceTypes"] = types
	}
	for terraformName, turbotName := range map[string]string{"severity": "severity", "notification_plan_id": "notificationPlanId"} {
		if value := d.Get(terraformName).(string); value != "" {
			input[turbotName] = value
		}
	}
	if action := d.Get("action").([]interface{}); len(action) > 0 {
		actionInput, err := guardrailActionInput(action[0].(map[string]interface{}))
		if err != nil {
			return nil, err
		}
		input["action"] = actionInput
	}

	blocks := guardrailSettingBlocks(d.Get("setting"))
	if err := validateGuardrailSettingNames(blocks, guardrailType); err != nil {
		return nil, err
	}
	var settings []interface{}
	for _, settingType := range guardrailType.PolicyTypes.Items {
		name := guardrailSettingName(guardrailType.Uri, settingType.Uri)
		if block, ok := blocks[name]; ok {
			setting, err := guardrailBlockInput(name, block)
			if err != nil {
				return nil, err
			}
			settings = append(settings, setting)
		} else if setting, ok := guardrailSettingDefault(name, &settingType); ok {
			settings = append(settings, setting)
		}
	}
	if len(settings) > 0 {
		input["settings"] = settings
	}
	return input, nil
}

// guardrailType is only read when settings changed: a setting whose block was removed is written
// back to the type's default.
func guardrailUpdateInput(d *schema.ResourceData, guardrailType *apiClient.GuardrailType) (map[string]interface{}, error) {
	input := map[string]interface{}{"id": d.Id()}

	for terraformName, turbotName := range map[string]string{"title": "title", "description": "description", "mode": "mode"} {
		if !d.HasChange(terraformName) {
			continue
		}
		if terraformName == "mode" {
			input[turbotName] = map[string]interface{}{"value": d.Get("mode")}
		} else {
			input[turbotName] = d.Get(terraformName)
		}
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
	if d.HasChange("grace_period") {
		if gracePeriod := d.Get("grace_period").(string); gracePeriod != "" {
			input["gracePeriod"] = gracePeriod
		} else {
			input["gracePeriod"] = nil
		}
	}
	if d.HasChange("action") {
		if action := d.Get("action").([]interface{}); len(action) > 0 {
			actionInput, err := guardrailActionInput(action[0].(map[string]interface{}))
			if err != nil {
				return nil, err
			}
			input["action"] = actionInput
		}
	}
	if d.HasChange("account_filter") || d.HasChange("account_filter_id") {
		if filter := d.Get("account_filter").(string); filter != "" {
			input["accountFilter"] = filter
		} else if filterId := d.Get("account_filter_id").(string); filterId != "" {
			input["accountFilterId"] = filterId
		}
	}
	if d.HasChange("resource_types") {
		// A list replaces the choice, and an empty one goes back to every type. Leaving it out would
		// change nothing, so removing the argument sends an empty list, never nothing.
		input["resourceTypes"] = guardrailResourceTypeList(d.Get("resource_types"))
	}
	// Left out of an update, each of these changes nothing, so removing the argument sends null: the
	// guardrail then follows its type's severity, or the default guardrail plan, again.
	for terraformName, turbotName := range map[string]string{"severity": "severity", "notification_plan_id": "notificationPlanId"} {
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
			input["resourceFilter"] = d.Get("resource_filter").(string)
		}
	}
	if d.HasChange("setting") {
		settings, err := guardrailUpdateSettings(d, guardrailType)
		if err != nil {
			return nil, err
		}
		if len(settings) > 0 {
			input["settings"] = settings
		}
	}
	return input, nil
}

func guardrailUpdateSettings(d *schema.ResourceData, guardrailType *apiClient.GuardrailType) ([]interface{}, error) {
	oldSettings, newSettings := d.GetChange("setting")
	oldBlocks := guardrailSettingBlocks(oldSettings)
	newBlocks := guardrailSettingBlocks(newSettings)
	if err := validateGuardrailSettingNames(newBlocks, guardrailType); err != nil {
		return nil, err
	}
	settingTypes := guardrailSettingTypesByName(guardrailType)

	var settings []interface{}
	for _, name := range sortedKeys(newBlocks) {
		if oldBlock, ok := oldBlocks[name]; ok && guardrailBlocksEqual(oldBlock, newBlocks[name]) {
			continue
		}
		setting, err := guardrailBlockInput(name, newBlocks[name])
		if err != nil {
			return nil, err
		}
		settings = append(settings, setting)
	}
	for _, name := range sortedKeys(oldBlocks) {
		if _, kept := newBlocks[name]; kept {
			continue
		}
		setting, ok := guardrailSettingDefault(name, settingTypes[name])
		if !ok {
			return nil, fmt.Errorf("setting %q has no default in guardrail type %s, so its block cannot be removed: give it a value instead", name, guardrailType.Uri)
		}
		settings = append(settings, setting)
	}
	return settings, nil
}

func setGuardrailState(d *schema.ResourceData, guardrail *apiClient.Guardrail) error {
	d.Set("type", guardrail.Type.Uri)
	d.Set("title", guardrail.Title)
	d.Set("description", guardrail.Description)
	d.Set("grace_period", guardrail.GracePeriod)
	d.Set("account_filter", guardrail.AccountFilter)
	d.Set("account_filter_id", guardrail.AccountFilterId)
	d.Set("resource_filter", guardrail.ResourceFilter)
	d.Set("resource_filter_id", guardrail.ResourceFilterId)
	d.Set("severity", guardrail.Severity)
	d.Set("tags", guardrail.Turbot.Tags)
	d.Set("akas", guardrail.Turbot.Akas)
	if err := d.Set("resource_types", guardrail.ResourceTypes()); err != nil {
		return err
	}

	priorBlocks := guardrailSettingBlocks(d.Get("setting"))
	var priorAction map[string]interface{}
	if action := d.Get("action").([]interface{}); len(action) > 0 && action[0] != nil {
		priorAction = action[0].(map[string]interface{})
	}
	settingTypes := guardrailSettingTypesByName(guardrail.Type)

	settings := []interface{}{}
	action := []interface{}{}
	for _, row := range guardrail.Settings.Items {
		name := guardrailSettingName(guardrail.Type.Uri, row.Type.Uri)
		switch name {
		case "mode":
			d.Set("mode", helpers.InterfaceToString(row.Value))
		case "action":
			action = append(action, guardrailBlockFromRow(row, priorAction))
		default:
			// A setting with no block takes the type's default, so a default-valued setting enters
			// state only when the configuration has a block for it. A non-default value with no
			// block is drift, and shows as a block to remove.
			priorBlock, inPrior := priorBlocks[name]
			if !inPrior && guardrailRowIsDefault(row, settingTypes[name]) {
				continue
			}
			block := guardrailBlockFromRow(row, priorBlock)
			block["type"] = name
			settings = append(settings, block)
		}
	}
	if err := d.Set("setting", settings); err != nil {
		return err
	}
	return d.Set("action", action)
}

// guardrailSettingName is the short name the API accepts as a setting's type: the setting's policy
// type name with the guardrail type's name stripped and its first letter lowered, so
// bucketVersioningGuardrailVersioning on bucketVersioningGuardrail is "versioning".
func guardrailSettingName(guardrailTypeUri, settingTypeUri string) string {
	typeName := guardrailTypeUri[strings.LastIndex(guardrailTypeUri, "/")+1:]
	segment := settingTypeUri[strings.LastIndex(settingTypeUri, "/")+1:]
	name := strings.TrimPrefix(segment, typeName)
	if name == "" || name == segment {
		return segment
	}
	return strings.ToLower(name[:1]) + name[1:]
}

func guardrailSettingTypesByName(guardrailType *apiClient.GuardrailType) map[string]*apiClient.GuardrailSettingType {
	byName := map[string]*apiClient.GuardrailSettingType{}
	if guardrailType == nil {
		return byName
	}
	for i := range guardrailType.PolicyTypes.Items {
		settingType := &guardrailType.PolicyTypes.Items[i]
		byName[guardrailSettingName(guardrailType.Uri, settingType.Uri)] = settingType
	}
	return byName
}

func validateGuardrailSettingNames(blocks map[string]map[string]interface{}, guardrailType *apiClient.GuardrailType) error {
	settingTypes := guardrailSettingTypesByName(guardrailType)
	for _, name := range sortedKeys(blocks) {
		if _, ok := settingTypes[name]; !ok {
			return fmt.Errorf("unknown setting %q for guardrail type %s. Valid settings: %s", name, guardrailType.Uri, strings.Join(sortedKeys(settingTypes), ", "))
		}
	}
	return nil
}

func guardrailSettingBlocks(settings interface{}) map[string]map[string]interface{} {
	blocks := map[string]map[string]interface{}{}
	set, ok := settings.(*schema.Set)
	if !ok || set == nil {
		return blocks
	}
	for _, element := range set.List() {
		block := element.(map[string]interface{})
		blocks[block["type"].(string)] = block
	}
	return blocks
}

func guardrailBlockInput(name string, block map[string]interface{}) (map[string]interface{}, error) {
	input, err := guardrailValueInput(block, "valueSource")
	if err != nil {
		return nil, fmt.Errorf("setting %q: %s", name, err)
	}
	input["type"] = name
	return input, nil
}

func guardrailActionInput(block map[string]interface{}) (map[string]interface{}, error) {
	input, err := guardrailValueInput(block, "value")
	if err != nil {
		return nil, fmt.Errorf("action: %s", err)
	}
	return input, nil
}

func guardrailValueInput(block map[string]interface{}, valueField string) (map[string]interface{}, error) {
	value, _ := block["value"].(string)
	template, _ := block["template"].(string)
	templateInput, _ := block["template_input"].(string)
	switch {
	case template != "" && value != "":
		return nil, fmt.Errorf("set either value, or template and template_input, not both")
	case template != "":
		return map[string]interface{}{"template": template, "templateInput": templateInput}, nil
	case templateInput != "":
		return nil, fmt.Errorf("template_input needs a template")
	case value == "":
		return nil, fmt.Errorf("set value, or template and template_input")
	}
	return map[string]interface{}{valueField: value}, nil
}

func guardrailSettingDefault(name string, settingType *apiClient.GuardrailSettingType) (map[string]interface{}, bool) {
	if settingType == nil {
		return nil, false
	}
	if value, ok := settingType.Schema["default"]; ok {
		return map[string]interface{}{"type": name, "value": value}, true
	}
	if settingType.DefaultTemplate != "" {
		return map[string]interface{}{"type": name, "template": settingType.DefaultTemplate, "templateInput": settingType.DefaultTemplateInput}, true
	}
	return nil, false
}

func guardrailRowIsDefault(row apiClient.GuardrailSetting, settingType *apiClient.GuardrailSettingType) bool {
	if settingType == nil {
		return false
	}
	if value, ok := settingType.Schema["default"]; ok {
		return row.Template == "" && reflect.DeepEqual(row.Value, value)
	}
	if settingType.DefaultTemplate == "" || row.Template != settingType.DefaultTemplate {
		return false
	}
	rowInput, _ := helpers.InterfaceToStringOrYaml(row.TemplateInput)
	defaultInput, _ := helpers.InterfaceToStringOrYaml(settingType.DefaultTemplateInput)
	return yamlEquivalent(rowInput, defaultInput)
}

// The prior value is kept when the server's is equivalent, so a value written in a different but
// equal form does not show as a change.
func guardrailBlockFromRow(row apiClient.GuardrailSetting, prior map[string]interface{}) map[string]interface{} {
	priorString := func(key string) string {
		value, _ := prior[key].(string)
		return value
	}
	block := map[string]interface{}{"value": "", "template": "", "template_input": ""}
	if row.Template != "" {
		templateInput, _ := helpers.InterfaceToStringOrYaml(row.TemplateInput)
		if yamlEquivalent(priorString("template_input"), templateInput) {
			templateInput = priorString("template_input")
		}
		block["template"] = row.Template
		block["template_input"] = templateInput
		return block
	}
	value := strings.TrimSuffix(row.ValueSource, "\n")
	if row.ValueSource == "" {
		value = helpers.InterfaceToString(row.Value)
	}
	if priorValue := priorString("value"); priorValue != "" && yamlEquivalent(priorValue, value) {
		value = priorValue
	}
	block["value"] = value
	return block
}

func guardrailBlocksEqual(a, b map[string]interface{}) bool {
	return yamlEquivalent(a["value"].(string), b["value"].(string)) &&
		a["template"] == b["template"] &&
		yamlEquivalent(a["template_input"].(string), b["template_input"].(string))
}

func suppressIfYamlEquivalent(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && yamlEquivalent(old, new)
}

func yamlEquivalent(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	equal, err := helpers.YamlStringsAreEqual(a, b)
	return err == nil && equal
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
