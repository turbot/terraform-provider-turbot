package turbot

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
)

// What a profile sends. Guardrails 5.61 refuses the generic createResource and updateResource for a profile, so it has
// its own mutations (createProfile, updateProfile, deleteProfile). They take these arguments and no others: not
// middle_name, directory_pool_id or last_login_timestamp, which only Guardrails sets, and not parent, profile_id or
// external_id on an update.
const (
	profileActive   = "Active"
	profileInactive = "Inactive"
)

// the arguments createProfile takes, under the name each has in the input. The parent is the directory the profile is in.
var profileCreateProperties = []interface{}{
	map[string]string{"parent": "directory"},
	"title", "profile_id", "email", "display_name", "given_name", "family_name", "picture", "external_id",
}

// the arguments updateProfile takes, besides the id and the status
var profileUpdateProperties = []interface{}{"title", "email", "display_name", "given_name", "family_name", "picture"}

// profileStatusInput is a status of the configuration in the enum Guardrails takes: ACTIVE or INACTIVE.
func profileStatusInput(status string) string {
	return strings.ToUpper(status)
}

// profileStatus is a status as the configuration spells it. Guardrails may give the enum (ACTIVE) or the word (Active).
func profileStatus(status string) string {
	switch strings.ToLower(status) {
	case "active":
		return profileActive
	case "inactive":
		return profileInactive
	}
	return status
}

func validateProfileStatus(v interface{}, k string) ([]string, []error) {
	if status, _ := v.(string); status != profileActive && status != profileInactive {
		return nil, []error{fmt.Errorf("%s must be %q or %q, got %q", k, profileActive, profileInactive, v)}
	}
	return nil, nil
}

func resourceTurbotProfile() *schema.Resource {
	return &schema.Resource{
		Create: resourceTurbotProfileCreate,
		Read:   resourceTurbotProfileRead,
		Update: resourceTurbotProfileUpdate,
		Delete: resourceTurbotProfileDelete,
		Exists: resourceTurbotProfileExists,
		// Guardrails has no field to update the directory, the profile id or the external id with. Nothing is replaced
		// for the person, because replacing a profile deletes it and the grants it holds.
		CustomizeDiff: customizeDiffs(
			refuseChangeInPlace("profile", "parent", "profile_id"),
			// Guardrails never returns the external id, so Terraform holds what it was given. After an import it holds
			// none, and the configured one goes into state with nothing sent.
			refuseChangeOnceHeld("profile", "external_id"),
			// Guardrails ignores an empty picture.
			refuseRemoval("profile", "picture"),
			// Guardrails sets these itself and no mutation takes them.
			refuseUnheldValues("profile", "middle_name", "directory_pool_id", "last_login_timestamp"),
		),
		Importer: &schema.ResourceImporter{
			State: resourceTurbotProfileImport,
		},
		Schema: map[string]*schema.Schema{
			// aka of the parent resource, which is the directory the profile is in
			"parent": {
				Type:     schema.TypeString,
				Required: true,
				// when doing a diff, the state file will contain the id of the parent but the config contains the aka,
				// so we need custom diff code
				DiffSuppressFunc: suppressIfAkaMatches("parent_akas"),
			},
			// when doing a read, fetch the parent akas to use in suppressIfAkaMatches
			"parent_akas": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"title": {
				Type:     schema.TypeString,
				Required: true,
			},
			"profile_id": {
				Type:     schema.TypeString,
				Required: true,
			},
			"display_name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"given_name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"family_name": {
				Type:     schema.TypeString,
				Required: true,
			},
			"email": {
				Type:     schema.TypeString,
				Required: true,
			},
			"directory_pool_id": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
			},
			"external_id": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"last_login_timestamp": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
			},
			"middle_name": {
				Type:     schema.TypeString,
				Optional: true,
				Computed: true,
			},
			"picture": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"status": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      profileActive,
				ValidateFunc: validateProfileStatus,
			},
		},
	}
}

func resourceTurbotProfileExists(d *schema.ResourceData, meta interface{}) (b bool, e error) {
	client := meta.(*apiClient.Client)
	id := d.Id()
	return client.ResourceExists(id)
}

// setProfileFromGuardrails puts what Guardrails holds for a profile into the ResourceData. Guardrails stores no field for
// the external id, so a profile comes back without one, and the value Terraform holds stays.
func setProfileFromGuardrails(d *schema.ResourceData, profile *apiClient.Profile) {
	d.Set("parent", profile.Parent)
	d.Set("title", profile.Title)
	d.Set("status", profileStatus(profile.Status))
	d.Set("email", profile.Email)
	d.Set("profile_id", profile.ProfileId)
	d.Set("display_name", profile.DisplayName)
	d.Set("given_name", profile.GivenName)
	d.Set("family_name", profile.FamilyName)
	d.Set("picture", profile.Picture)
	d.Set("middle_name", profile.MiddleName)
	d.Set("directory_pool_id", profile.DirectoryPoolId)
	d.Set("last_login_timestamp", profile.LastLoginTimestamp)
	if profile.ExternalId != "" {
		d.Set("external_id", profile.ExternalId)
	}
}

func resourceTurbotProfileCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	// build mutation data
	input := mapFromResourceData(d, profileCreateProperties)
	status := d.Get("status").(string)
	input["status"] = profileStatusInput(status)

	// do create
	profile, err := client.CreateProfile(input)
	if err != nil {
		return err
	}

	// assign the id first: the profile exists in Guardrails now, so a failure below must not leave it out of state
	d.SetId(profile.Turbot.Id)
	// createProfile makes every profile Active, whatever status it is sent, so an inactive one is made so by an update.
	if status == profileInactive && profileStatus(profile.Status) != profileInactive {
		updated, err := client.UpdateProfile(map[string]interface{}{"id": profile.Turbot.Id, "status": profileStatusInput(status)})
		if err != nil {
			// What Guardrails holds is the truth the next plan compares with.
			setProfileFromGuardrails(d, profile)
			return fmt.Errorf("the profile %s was created, but making it %s failed: %s", profile.Turbot.Id, status, err)
		}
		profile = updated
	}
	// set parent_akas property by loading resource and fetching the akas
	storeAkasOfNewObject(profile.Turbot.ParentId, "parent_akas", d, meta)
	// assign results back into ResourceData
	setProfileFromGuardrails(d, profile)
	return nil
}

func resourceTurbotProfileRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()

	profile, err := client.ReadProfile(id)
	if err != nil {
		if errors.NotFoundError(err) {
			// profile was not found - clear id
			d.SetId("")
		}
		return err
	}

	// assign results back into ResourceData
	setProfileFromGuardrails(d, profile)
	/// set parent_akas property by loading resource and fetching the akas
	return storeAkas(profile.Turbot.ParentId, "parent_akas", d, meta)
}

func resourceTurbotProfileUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	// The arguments updateProfile takes. A change to any other (the external id of an imported profile, which Guardrails
	// does not store) sends nothing: the value is already in the ResourceData and so in state.
	sent := false
	for _, arg := range append([]interface{}{"status"}, profileUpdateProperties...) {
		if d.HasChange(arg.(string)) {
			sent = true
		}
	}
	if !sent {
		return nil
	}

	// build mutation data
	input := mapFromResourceData(d, profileUpdateProperties)
	input["status"] = profileStatusInput(d.Get("status").(string))
	input["id"] = d.Id()

	profile, err := client.UpdateProfile(input)
	if err != nil {
		return err
	}

	// assign results back into ResourceData
	setProfileFromGuardrails(d, profile)
	// set parent_akas property by loading resource and fetching the akas
	return storeAkas(profile.Turbot.ParentId, "parent_akas", d, meta)
}

func resourceTurbotProfileDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()
	err := client.DeleteProfile(id)
	if err != nil {
		return err
	}

	// clear the id to show we have deleted
	d.SetId("")
	return nil
}

func resourceTurbotProfileImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if err := resourceTurbotProfileRead(d, meta); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}
