package turbot

import (
	"fmt"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
	"github.com/turbot/terraform-provider-turbot/helpers"
	"gopkg.in/yaml.v2"
)

var policySettingInputProperties = []interface{}{"value", "precedence", "template", "template_input", "note", "valid_from_timestamp", "valid_to_timestamp", "type", "resource"}

func getPolicySettingUpdateProperties() []interface{} {
	excludedProperties := []string{"type", "resource"}
	return helpers.RemoveProperties(policySettingInputProperties, excludedProperties)
}
func resourceTurbotPolicySetting() *schema.Resource {
	return &schema.Resource{
		Create: resourceTurbotPolicySettingCreate,
		Read:   resourceTurbotPolicySettingRead,
		Update: resourceTurbotPolicySettingUpdate,
		Delete: resourceTurbotPolicySettingDelete,
		Exists: resourceTurbotPolicySettingExists,
		// With a pgp_key the state holds the value encrypted, so a changed value is found by its hash.
		CustomizeDiff: customizePolicySettingDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotPolicySettingImport,
		},
		Schema: map[string]*schema.Schema{
			"type": {
				Type:     schema.TypeString,
				Required: true,
				ForceNew: true,
			},
			"resource": {
				Type:             schema.TypeString,
				Required:         true,
				DiffSuppressFunc: suppressIfAkaMatches("resource_akas"),
				ForceNew:         true,
			},
			"resource_akas": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"value": {
				Type:             schema.TypeString,
				Optional:         true,
				DiffSuppressFunc: suppressIfEncryptedOrValueSourceMatches,
			},
			"value_source": {
				Type:      schema.TypeString,
				Computed:  true,
				Sensitive: true,
			},
			"value_key_fingerprint": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"value_source_key_fingerprint": {
				Type:     schema.TypeString,
				Computed: true,
			},
			// A salted argon2id hash of the configured value, kept only with a pgp_key: the encrypted value beside it
			// cannot be compared with the configured one (helpers.HashSecret).
			"value_hash": {
				Type:      schema.TypeString,
				Computed:  true,
				Sensitive: true,
			},
			"precedence": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "REQUIRED",
				ValidateFunc: validatePolicySettingPrecedence,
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
			"note": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"valid_from_timestamp": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"valid_to_timestamp": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"value_source_used": {
				Type:     schema.TypeBool,
				Computed: true,
			},
			"pgp_key": {
				Type:     schema.TypeString,
				ForceNew: true,
				Optional: true,
			},
		},
	}
}

func resourceTurbotPolicySettingExists(d *schema.ResourceData, meta interface{}) (b bool, e error) {
	// Exists - This is called to verify a resource still exists. It is called prior to Read,
	// and lowers the burden of Read to be able to assume the resource exists.
	client := meta.(*apiClient.Client)
	id := d.Id()

	_, err := client.ReadPolicySetting(id)
	if err != nil {
		if errors.NotFoundError(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func resourceTurbotPolicySettingCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	policyTypeUri := d.Get("type").(string)
	resourceAka := d.Get("resource").(string)

	// check if the policy type is installed -- is the mod installed?
	policyType, err := client.FindPolicyType(policyTypeUri)
	if err != nil {
		return err
	}
	if policyType.ModUri == "" {
		return fmt.Errorf("policy type %s not found. Is the mod installed?", policyTypeUri)
	}

	// check if the folder exists - search by parent and folder title
	existingSetting, err := client.FindPolicySetting(policyTypeUri, resourceAka)
	if err != nil {
		return err
	}
	if existingSetting.Value != nil {
		return fmt.Errorf("A policy setting for policy type: '%s', resource: '%s' already exists ( id: %s ). To manage the existing setting using Terraform, import it using command 'terraform import <resource_address> <id>'",
			policyTypeUri, resourceAka, existingSetting.Turbot.Id)
	}

	// NOTE:  turbot policy settings have a value and a valueSource property
	// - value is the type property value, with the type dependent on the policy schema
	// - valueSource is the yaml representation of the policy.
	//	as we are not sure of the value format provided, we try multiple times, relying on the policy validation to
	//	reject invalid values
	// 1) pass value as 'value'
	// 2) pass value as 'valueSource'. update d.value to be the yaml parsed version of 'value'
	input := mapFromResourceData(d, policySettingInputProperties)
	// the configured value, before a retry as valueSource changes what d holds
	configuredValue := d.Get("value").(string)

	if value, ok := d.GetOk("template_input"); ok {
		// NOTE: ParseYamlString doesn't validate input as valid YAML format, on error it returns value
		valueString := fmt.Sprintf("%v", value)
		input["templateInput"], err = helpers.ParseYamlString(valueString)
	}

	policySetting, err := client.CreatePolicySetting(input)
	if err != nil {
		if !errors.FailedValidationError(err) {
			d.SetId("")
			return err
		}
		// so we have a data validation error, try the value source
		input["valueSource"] = input["value"]
		delete(input, "value")
		// try again
		policySetting, err = client.CreatePolicySetting(input)
		if err != nil {
			d.SetId("")
			return err
		}
		// update state value setting with yaml parsed valueSource
		setValueFromValueSource(input["valueSource"].(string), d)
	}
	// if pgp_key has been supplied, encrypt value and value_source
	if err := storeValue(d, policySetting); err != nil {
		return err
	}
	if err := storeValueHash(d, configuredValue); err != nil {
		return err
	}
	// set akas properties by loading resource and fetching the akas
	if err := storeAkas(resourceAka, "resource_akas", d, meta); err != nil {
		return err
	}

	// NOTE: TemplateInput can be string or array of strings
	// - In case of string, we return string
	// - In array of strings, we return a valid YAML string
	templateInput, err := helpers.InterfaceToStringOrYaml(policySetting.TemplateInput)
	if err != nil {
		return err
	}
	// assign read properties
	d.Set("precedence", policySetting.Precedence)
	d.Set("template", policySetting.Template)
	d.Set("template_input", templateInput)
	d.Set("note", policySetting.Note)
	d.Set("valid_from_timestamp", policySetting.ValidFromTimestamp)
	d.Set("valid_to_timestamp", policySetting.ValidToTimestamp)
	d.Set("type", policySetting.Type.Uri)
	// assign the id
	d.SetId(policySetting.Turbot.Id)

	return nil
}

func resourceTurbotPolicySettingRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()

	policySetting, err := client.ReadPolicySetting(id)
	if err != nil {
		if errors.NotFoundError(err) {
			// setting was not found - clear id
			d.SetId("")
		}
		return err
	}

	// set akas properties by loading resource and fetching the akas
	if err := storeAkas(policySetting.Turbot.ResourceId, "resource_akas", d, meta); err != nil {
		return err
	}

	// NOTE: TemplateInput can be string or array of strings
	// - In case of string, we return string
	// - In array of strings, we return a valid YAML string
	templateInput, err := helpers.InterfaceToStringOrYaml(policySetting.TemplateInput)

	if err != nil {
		return err
	}
	// assign results back into ResourceData
	// if pgp_key has been supplied, encrypt value and value_source
	if err := storeValue(d, policySetting); err != nil {
		return err
	}
	d.Set("precedence", policySetting.Precedence)
	d.Set("resource", policySetting.Turbot.ResourceId)
	d.Set("template", policySetting.Template)
	d.Set("template_input", templateInput)
	d.Set("note", policySetting.Note)
	d.Set("valid_from_timestamp", policySetting.ValidFromTimestamp)
	d.Set("valid_to_timestamp", policySetting.ValidToTimestamp)
	d.Set("type", policySetting.Type.Uri)
	return nil
}

func resourceTurbotPolicySettingUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()

	// NOTE:  turbot policy settings have a value and a valueSource property
	// - value is the type property value, with the type dependent on the policy schema
	// - valueSource is the yaml representation of the policy.
	//	as we are not sure of the value format provided, we try multiple times, relying on the policy validation to
	//	reject invalid values
	// 1) pass value as 'value'
	// 2) pass value as 'valueSource'. update d.value to be the yaml parsed version of 'value'
	input := mapFromResourceData(d, getPolicySettingUpdateProperties())
	input["id"] = id

	// With a pgp_key the state holds the value encrypted, so the value d holds is never sent. Guardrails replaces the
	// whole setting on an update, so leaving the value out would clear it: the update carries the real value instead.
	_, encrypted := d.GetOk("pgp_key")
	newValue, valueRemoved := "", false
	if encrypted {
		delete(input, "value")
		switch {
		case d.HasChange("value_source"):
			// The value changed: the plan carries the configured one in value_source (customizePolicySettingDiff).
			_, carried := d.GetChange("value_source")
			newValue = carried.(string)
			input["value"] = newValue
		case d.HasChange("value_hash"):
			// The configuration no longer sets a value.
			valueRemoved = true
		default:
			if oldHash, _ := d.GetChange("value_hash"); oldHash.(string) != "" {
				// The value is unchanged: send the one Guardrails holds.
				current, err := client.ReadPolicySetting(id)
				if err != nil {
					return err
				}
				if current.ValueSource != "" {
					input["valueSource"] = current.ValueSource
				}
			}
		}
	}

	var err error
	if value, ok := d.GetOk("template_input"); ok {
		// NOTE: ParseYamlString doesn't validate input as valid YAML format, on error it just returns the value
		valueString := fmt.Sprintf("%v", value)
		input["templateInput"], err = helpers.ParseYamlString(valueString)
	}

	policySetting, err := client.UpdatePolicySetting(input)
	if err != nil {
		// a retry as valueSource needs a value to retry with
		if _, hasValue := input["value"]; !hasValue || !errors.FailedValidationError(err) {
			d.SetId("")
			return err
		}
		// so we have a data validation error - try using value as valueSource
		input["valueSource"] = input["value"]
		delete(input, "value")
		// try again
		policySetting, err = client.UpdatePolicySetting(input)
		if err != nil {
			d.SetId("")
			return err
		}
		// update state value setting with yaml parsed valueSource
		setValueFromValueSource(input["valueSource"].(string), d)
	}

	if encrypted {
		// encrypt what Guardrails now holds, in place of the clear value the plan carried
		if err := storeValue(d, policySetting); err != nil {
			return err
		}
		switch {
		case newValue != "":
			if err := storeValueHash(d, newValue); err != nil {
				return err
			}
		case valueRemoved:
			d.Set("value_hash", "")
		}
	}

	// NOTE: TemplateInput can be string or array of strings
	// - In case of string, we return string
	// - In array of strings, we return a valid YAML string
	templateInput, err := helpers.InterfaceToStringOrYaml(policySetting.TemplateInput)
	if err != nil {
		return err
	}

	//assign read properties
	d.Set("precedence", policySetting.Precedence)
	d.Set("template", policySetting.Template)
	d.Set("template_input", templateInput)
	d.Set("note", policySetting.Note)
	d.Set("valid_from_timestamp", policySetting.ValidFromTimestamp)
	d.Set("valid_to_timestamp", policySetting.ValidToTimestamp)
	d.Set("type", policySetting.Type.Uri)
	return nil
}

// validatePolicySettingPrecedence accepts the two values of Guardrails' PolicySettingPrecedence
// enum. The API rejects anything else, including lowercase spellings, when it creates the setting,
// so catch it at plan time instead.
func validatePolicySettingPrecedence(v interface{}, k string) ([]string, []error) {
	switch s := v.(string); s {
	case "REQUIRED", "RECOMMENDED":
		return nil, nil
	default:
		return nil, []error{fmt.Errorf("%q must be REQUIRED or RECOMMENDED, got %q", k, s)}
	}
}

func setValueFromValueSource(valueSource string, d *schema.ResourceData) {
	var i interface{}
	yaml.Unmarshal([]byte(valueSource), &i)
	d.Set("value", fmt.Sprintf("%v", i))
	d.Set("value_source", valueSource)
	d.Set("value_source_used", true)
}

func resourceTurbotPolicySettingDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()
	err := client.DeletePolicySetting(id)
	if err != nil {
		return err
	}

	// clear the id to show we have deleted
	d.SetId("")

	return nil
}

func resourceTurbotPolicySettingImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if err := resourceTurbotPolicySettingRead(d, meta); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

func buildPayload(d *schema.ResourceData) map[string]string {
	commandPayload := map[string]string{
		"value":              d.Get("value").(string),
		"precedence":         d.Get("precedence").(string),
		"template":           d.Get("template").(string),
		"templateInput":      d.Get("template_input").(string),
		"note":               d.Get("note").(string),
		"validFromTimestamp": d.Get("valid_from_timestamp").(string),
		"validToTimestamp":   d.Get("valid_to_timestamp").(string),
	}
	// remove nil entries from commandPayload
	for k, v := range commandPayload {
		if v == "" {
			delete(commandPayload, k)
		}
	}
	return commandPayload
}

// If a pgp key is present, value will be encrypted so we cannot perform diff; customizePolicySettingDiff plans the change
// If valueSource was used, suppress diff if value source matches
func suppressIfEncryptedOrValueSourceMatches(_, old, new string, d *schema.ResourceData) bool {
	_, keyPresent := d.GetOk("pgp_key")
	if keyPresent && d.Id() != "" {
		// customizePolicySettingDiff plans a changed value, in Sensitive attributes, so the plan never prints it
		return true
	}
	// if old value is not set, do not suppress - cannot be encrypted and value source will not have been used
	if old == "" {
		return false
	}

	// Return true if the diff should be suppressed, false to retain it.
	if d.Get("value_source_used").(bool) {
		old = d.Get("value_source").(string)
	}
	return new == old
}

// write value and value_source to ResourceData, encrypting if a pgp key was provided
func storeValue(d *schema.ResourceData, setting *apiClient.PolicySetting) error {
	// NOTE: turbot policy settings have a value and a valueSource property
	// - value is the type property value, with the type dependent on the policy schema
	// - valueSource is the yaml representation of the policy.

	if pgpKey, ok := d.GetOk("pgp_key"); ok {
		// NOTE: If it is a complex type (object/array) then the diff calculation will use the value_source so the precise format is not critical
		// format the value as a string to allow us to handle object/array values using a string schema
		valueFingerprint, encryptedValue, err := helpers.EncryptValue(pgpKey.(string), helpers.InterfaceToString(setting.Value))
		var valueSourceFingerprint, encryptedValueSource string
		if err == nil {
			valueSourceFingerprint, encryptedValueSource, err = helpers.EncryptValue(pgpKey.(string), setting.ValueSource)
		}
		if err != nil {
			// never leave the value in clear in the state; the next plan sends the configured one again
			d.Set("value", "")
			d.Set("value_source", "")
			d.Set("value_hash", "")
			return err
		}
		d.Set("value", encryptedValue)
		d.Set("value_key_fingerprint", valueFingerprint)
		d.Set("value_source", encryptedValueSource)
		d.Set("value_source_key_fingerprint", valueSourceFingerprint)
	} else {
		d.Set("value", helpers.InterfaceToString(setting.Value))
		d.Set("value_source", setting.ValueSource)
	}

	return nil
}

// storeValueHash saves the hash of the configured value beside the encrypted one, with a pgp key only. A value that
// cannot be hashed is cleared from the state, so the next plan sends the configured one again.
func storeValueHash(d *schema.ResourceData, value string) error {
	if _, ok := d.GetOk("pgp_key"); !ok || value == "" {
		return nil
	}
	hash, err := helpers.HashSecret(value)
	if err != nil {
		d.Set("value", "")
		d.Set("value_source", "")
		d.Set("value_hash", "")
		return err
	}
	d.Set("value_hash", hash)
	return nil
}

// customizePolicySettingDiff plans a changed value when a pgp_key is set. The value diff itself stays suppressed
// (suppressIfEncryptedOrValueSourceMatches), so the plan never prints it: a configured value that no longer matches the
// saved hash goes in value_source, which is Sensitive, and the update sends it from there. A state with no hash
// (written before it existed, or by an import) plans one update that sends the configured value.
func customizePolicySettingDiff(d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || d.Get("pgp_key").(string) == "" {
		return nil
	}
	if !d.NewValueKnown("value") {
		// known only at apply, when Terraform plans again with it
		if err := d.SetNewComputed("value_source"); err != nil {
			return err
		}
		return d.SetNewComputed("value_hash")
	}
	// A configuration that sets no value reads back as the state's, which is the encrypted text: count that as none.
	stored, configured := d.GetChange("value")
	value := configured.(string)
	if value == stored.(string) {
		value = ""
	}
	hash, _ := d.GetChange("value_hash")
	switch {
	case value == "" && hash.(string) == "":
		return nil
	case value == "":
		// the configuration no longer sets a value
		return d.SetNewComputed("value_hash")
	case helpers.SecretMatchesHash(value, hash.(string)):
		return nil
	}
	if err := d.SetNew("value_source", value); err != nil {
		return err
	}
	return d.SetNewComputed("value_hash")
}

func suppressIfTemplateInputEquivalent(k, old, new string, d *schema.ResourceData) bool {
	if old == "" {
		return false
	}
	equivalent, err := helpers.YamlStringsAreEqual(old, new)
	if err != nil {
		return false
	}

	return equivalent
}
