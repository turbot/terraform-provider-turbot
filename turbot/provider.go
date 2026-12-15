package turbot

import (
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/hashicorp/terraform/terraform"
	"github.com/turbot/terraform-provider-turbot/apiClient"
)

func Provider() terraform.ResourceProvider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"access_key": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"secret_key": {
				Type:      schema.TypeString,
				Optional:  true,
				Sensitive: true,
			},
			"workspace": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"profile": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"credentials_file": {
				Type:     schema.TypeString,
				Optional: true,
			},
			// request_timeout bounds a single GraphQL request. Accepts a Go duration string
			// ("30s", "10m"). Empty falls back to apiClient.DefaultRequestTimeout. Guardrails
			// operations can be genuinely slow, so this exists to stop an indefinitely-hung
			// connection, not to enforce a tight latency budget.
			"request_timeout": {
				Type:     schema.TypeString,
				Optional: true,
			},
		},

		ResourcesMap: map[string]*schema.Resource{
			"turbot_control_mute":            resourceTurbotControlMute(),
			"turbot_exemption":               resourceTurbotExemption(),
			"turbot_file":                    resourceTurbotFile(),
			"turbot_folder":                  resourceTurbotFolder(),
			"turbot_google_directory":        resourceGoogleDirectory(),
			"turbot_grant":                   resourceTurbotGrant(),
			"turbot_grant_activation":        resourceTurbotGrantActivation(),
			"turbot_guardrail":               resourceTurbotGuardrail(),
			"turbot_ldap_directory":          resourceTurbotLdapDirectory(),
			"turbot_local_directory":         resourceTurbotLocalDirectory(),
			"turbot_local_directory_user":    resourceTurbotLocalDirectoryUser(),
			"turbot_mod":                     resourceTurbotMod(),
			"turbot_notification_plan":       resourceTurbotNotificationPlan(),
			"turbot_notification_template":   resourceTurbotNotificationTemplate(),
			"turbot_policy_pack":             resourceTurbotPolicyPack(),
			"turbot_policy_pack_attachment":  resourceTurbotPolicyPackAttachment(),
			"turbot_policy_setting":          resourceTurbotPolicySetting(),
			"turbot_profile":                 resourceTurbotProfile(),
			"turbot_resource":                resourceTurbotResource(),
			"turbot_saml_directory":          resourceTurbotSamlDirectory(),
			"turbot_shadow_resource":         resourceTurbotShadowResource(),
			"turbot_smart_folder":            resourceTurbotSmartFolder(),
			"turbot_smart_folder_attachment": resourceTurbotSmartFolderAttachemnt(),
			"turbot_turbot_directory":        resourceTurbotTurbotDirectory(),
			"turbot_typed_filter":            resourceTurbotTypedFilter(),
			"turbot_watch":                   resourceTurbotWatch(),
			//"turbot_group_profile":           resourceTurbotGroupProfile(),
		},
		DataSourcesMap: map[string]*schema.Resource{
			"turbot_control":               dataSourceTurbotControl(),
			"turbot_notification_plan":     dataSourceTurbotNotificationPlan(),
			"turbot_notification_template": dataSourceTurbotNotificationTemplate(),
			"turbot_policy_value":          dataSourceTurbotPolicyValue(),
			"turbot_resource":              dataSourceTurbotResource(),
		},

		ConfigureFunc: providerConfigure,
	}
}

func providerConfigure(d *schema.ResourceData) (interface{}, error) {
	config := apiClient.ClientConfig{
		Credentials: apiClient.ClientCredentials{
			AccessKey: d.Get("access_key").(string),
			SecretKey: d.Get("secret_key").(string),
			Workspace: d.Get("workspace").(string),
		},
		Profile:         d.Get("profile").(string),
		CredentialsPath: d.Get("credentials_file").(string),
	}

	// Parse the optional request_timeout duration. An invalid value is a config error rather than
	// a silent fallback: silently ignoring a mistyped timeout would hide the operator's intent.
	if raw := d.Get("request_timeout").(string); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid request_timeout %q: %s", raw, err.Error())
		}
		if timeout < 0 {
			return nil, fmt.Errorf("invalid request_timeout %q: must not be negative", raw)
		}
		config.RequestTimeout = timeout
	}

	client, err := apiClient.CreateClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create client: %s", err.Error())
	}
	log.Println("[INFO] Turbot API client initialized, now validating...", client)
	if err = client.Validate(); err != nil {
		return nil, err
	}
	return client, nil
}
