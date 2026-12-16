package turbot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
	"math"
	"regexp"
	"strconv"
)

func dataSourceTurbotPolicyValue() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceTurbotPolicyValueRead,

		Schema: map[string]*schema.Schema{
			"resource": {
				Type:     schema.TypeString,
				Required: true,
			},
			"type": {
				Type:     schema.TypeString,
				Required: true,
			},
			"value": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"value_source": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"precedence": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"state": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"reason": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"details": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"setting_id": {
				Type:     schema.TypeString,
				Computed: true,
			},
		},
	}
}
func dataSourceTurbotPolicyValueRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	policyTypeUri := d.Get("type").(string)
	resourceAka := d.Get("resource").(string)

	policyValue, err := client.ReadPolicyValue(policyTypeUri, resourceAka)
	if err != nil {
		if errors.NotFoundError(err) {
			// setting was not found - clear id
			d.SetId("")
		}
		return err
	}

	// assign results back into ResourceData
	d.SetId(policyValue.Turbot.Id)

	value, err := formatPolicyValue(policyValue.Value)
	if err != nil {
		d.SetId("")
		return fmt.Errorf("error reading policy value of %s: %s", policyTypeUri, err)
	}
	d.Set("value", value)
	d.Set("value_source", policyValue.Setting.ValueSource)
	d.Set("precedence", policyValue.Precedence)
	d.Set("state", policyValue.State)
	d.Set("reason", policyValue.Reason)
	d.Set("details", policyValue.Details)
	d.Set("setting_id", policyValue.Setting.Turbot.Id)
	return nil
}

var wholeNumber = regexp.MustCompile(`^-?[0-9]+$`)

// formatPolicyValue turns a policy value into the string the data source returns in `value`. Text, true, false and
// small numbers are written as they are. A list or an object is written as JSON, which jsondecode reads back. A whole
// number is written with all its digits, and no value is an empty string.
func formatPolicyValue(value interface{}) (string, error) {
	switch v := value.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case json.Number:
		return formatPolicyNumber(v), nil
	case []interface{}, map[string]interface{}:
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		// <, > and & stay as written, so the value reads as the policy shows it.
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(v); err != nil {
			return "", err
		}
		return string(bytes.TrimRight(buf.Bytes(), "\n")), nil
	}
	return fmt.Sprintf("%v", value), nil
}

// formatPolicyNumber writes a number with every digit of a whole number (never 1.2345678901e+10). Any other number is
// written as it always was: the shortest text that reads back as the same float64.
func formatPolicyNumber(n json.Number) string {
	text := n.String()
	if wholeNumber.MatchString(text) {
		return text
	}
	f, err := n.Float64()
	if err != nil {
		return text
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		// 1e3 and 1.0 are whole numbers too
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprintf("%v", f)
}
