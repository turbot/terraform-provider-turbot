package turbot

import (
	"github.com/hashicorp/terraform/helper/schema"
	"github.com/turbot/terraform-provider-turbot/apiClient"
	"github.com/turbot/terraform-provider-turbot/errors"
	"github.com/turbot/terraform-provider-turbot/helpers"
	"strings"
)

// these are the properties which must be passed to a create/update call
// each element in the array is either a map, defining an explicit mapping, or a string, which is the terraform property name
// this is automatically mapped to the turbot property name by converting snake -> camel case

var googleDirectoryInputProperties = []interface{}{
	// explicit mapping
	map[string]string{"hosted_name": "hostedDomain"},
	"title", "parent", "client_id", "description", "client_secret", "profile_id_template", "tags"}

// exclude properties from input map to make a update call
func getGoogleDirectoryUpdateProperties() []interface{} {
	excludedProperties := []string{"profile_id_template", "tags"}
	return helpers.RemoveProperties(googleDirectoryInputProperties, excludedProperties)
}

func resourceGoogleDirectory() *schema.Resource {
	return &schema.Resource{
		Create: resourceTurbotGoogleDirectoryCreate,
		Read:   resourceTurbotGoogleDirectoryRead,
		Update: resourceTurbotGoogleDirectoryUpdate,
		Delete: resourceTurbotGoogleDirectoryDelete,
		Exists: resourceTurbotGoogleDirectoryExists,
		// With a pgp_key the state holds the client secret encrypted, so a changed secret is found by its hash.
		CustomizeDiff: customizeGoogleDirectoryDiff,
		Importer: &schema.ResourceImporter{
			State: resourceTurbotGoogleDirectoryImport,
		},
		Schema: map[string]*schema.Schema{
			// aka of the parent resource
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
			"profile_id_template": {
				Type:     schema.TypeString,
				Required: true,
			},
			"client_id": {
				Type:     schema.TypeString,
				Required: true,
			},
			"client_secret": {
				Type:             schema.TypeString,
				Required:         true,
				Sensitive:        true,
				DiffSuppressFunc: suppressIfClientSecretPresent,
			},
			"description": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"pgp_key": {
				Type:     schema.TypeString,
				ForceNew: true,
				Optional: true,
			},
			"directory_type": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"status": {
				Type:     schema.TypeString,
				Computed: true,
			},
			"key_fingerprint": {
				Type:     schema.TypeString,
				Computed: true,
			},
			// A salted argon2id hash of the client secret, kept only with a pgp_key: the encrypted secret beside it
			// cannot be compared with the configured one (helpers.HashSecret).
			"client_secret_hash": {
				Type:      schema.TypeString,
				Computed:  true,
				Sensitive: true,
			},
			"pool_id": {
				Type:       schema.TypeString,
				Optional:   true,
				Deprecated: "pool_id has been deprecated and is not used.",
			},
			"hosted_name": {
				Type:     schema.TypeString,
				Optional: true,
			},
			"group_id_template": {
				Type:       schema.TypeString,
				Optional:   true,
				Deprecated: "group_id_template has been deprecated and is not used",
			},
			"login_name_template": {
				Type:       schema.TypeString,
				Optional:   true,
				Deprecated: "login_name_template has been deprecated and is not used",
			},
			"tags": {
				Type:     schema.TypeMap,
				Optional: true,
			},
		},
	}
}

func resourceTurbotGoogleDirectoryExists(d *schema.ResourceData, meta interface{}) (b bool, e error) {
	client := meta.(*apiClient.Client)
	id := d.Id()
	return client.ResourceExists(id)
}

func resourceTurbotGoogleDirectoryCreate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	// build mutation input
	input := mapFromResourceData(d, googleDirectoryInputProperties)
	input["status"] = "ACTIVE"
	turbotMetadata, err := client.CreateGoogleDirectory(input)
	if err != nil {
		return err
	}
	// assign computed properties
	if err = storeClientSecret(d, input["clientSecret"].(string)); err != nil {
		return err
	}
	// set parent_akas property by loading parent resource and fetching the akas
	if err := storeAkas(turbotMetadata.ParentId, "parent_akas", d, meta); err != nil {
		return err
	}
	// assign the id
	d.SetId(turbotMetadata.Id)
	d.Set("status", input["status"])
	d.Set("directory_type", input["directoryType"])
	return nil
}

func resourceTurbotGoogleDirectoryRead(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()

	googleDirectory, err := client.ReadGoogleDirectory(id)
	if err != nil {
		if errors.NotFoundError(err) {
			// directory was not found - clear id
			d.SetId("")
		}
		return err
	}

	// assign results back into ResourceData
	d.Set("parent", googleDirectory.Parent)
	d.Set("title", googleDirectory.Title)
	d.Set("directory_type", googleDirectory.DirectoryType)
	d.Set("status", strings.ToUpper(googleDirectory.Status))
	d.Set("profile_id_template", googleDirectory.ProfileIdTemplate)
	d.Set("description", googleDirectory.Description)
	d.Set("client_id", googleDirectory.ClientID)
	d.Set("pool_id", googleDirectory.PoolId)
	d.Set("group_id_template", googleDirectory.GroupIdTemplate)
	d.Set("login_name_template", googleDirectory.LoginNameTemplate)
	d.Set("hosted_name", googleDirectory.HostedDomain)
	d.Set("tags", googleDirectory.Turbot.Tags)
	// set parent_akas property by loading parent resource and fetching the akas
	return storeAkas(googleDirectory.Turbot.ParentId, "parent_akas", d, meta)
}

func resourceTurbotGoogleDirectoryUpdate(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)

	// build mutation payload
	input := mapFromResourceData(d, getGoogleDirectoryUpdateProperties())
	input["id"] = d.Id()
	// With a pgp_key the state holds the secret encrypted, and an unchanged secret comes from the state: never send
	// that. Guardrails keeps the secret an update leaves out. Without a pgp_key the state holds the secret itself and
	// every update carries it, as before.
	_, encrypted := d.GetOk("pgp_key")
	secretChanged := d.HasChange("client_secret")
	if encrypted && !secretChanged {
		delete(input, "clientSecret")
	}
	// do update
	turbotMetadata, err := client.UpdateGoogleDirectory(input)
	if err != nil {
		if encrypted && secretChanged {
			// The new secret is in the plan in clear: put the encrypted one back so a failed update never saves it.
			oldSecret, _ := d.GetChange("client_secret")
			oldHash, _ := d.GetChange("client_secret_hash")
			d.Set("client_secret", oldSecret)
			d.Set("client_secret_hash", oldHash)
		}
		return err
	}
	// store client secret, encrypting if a pgp key was provided
	if !encrypted || secretChanged {
		if err := storeClientSecret(d, input["clientSecret"].(string)); err != nil {
			return err
		}
	}
	// set parent_akas property by loading parent resource and fetching the akas
	return storeAkas(turbotMetadata.ParentId, "parent_akas", d, meta)
}

func resourceTurbotGoogleDirectoryDelete(d *schema.ResourceData, meta interface{}) error {
	client := meta.(*apiClient.Client)
	id := d.Id()
	err := client.DeleteResource(id)
	if err != nil {
		return err
	}

	// clear the id to show we have deleted
	d.SetId("")
	return nil
}

func resourceTurbotGoogleDirectoryImport(d *schema.ResourceData, meta interface{}) ([]*schema.ResourceData, error) {
	if err := resourceTurbotGoogleDirectoryRead(d, meta); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, nil
}

// write client secret to ResourceData, encrypting if a pgp key was provided. With a pgp key the state also gets the
// secret's hash, which the plan checks the configured secret against. A secret that cannot be encrypted or hashed is
// cleared from the state rather than kept in clear; the next plan then sends the configured one again.
func storeClientSecret(d *schema.ResourceData, clientSecret string) error {
	pgpKey, ok := d.GetOk("pgp_key")
	if !ok {
		d.Set("client_secret", clientSecret)
		return nil
	}
	fingerprint, encrypted, err := helpers.EncryptValue(pgpKey.(string), clientSecret)
	if err == nil {
		var hash string
		if hash, err = helpers.HashSecret(clientSecret); err == nil {
			d.Set("client_secret", encrypted)
			d.Set("key_fingerprint", fingerprint)
			d.Set("client_secret_hash", hash)
			return nil
		}
	}
	d.Set("client_secret", "")
	d.Set("client_secret_hash", "")
	return err
}

// suppressIfClientSecretPresent hides a client_secret diff that is no change. Guardrails never returns the secret, so
// the state holds what was last sent. Without a pgp_key that is the secret itself, compared as Terraform does. With
// one it is the encrypted secret, so the configured secret is checked against the hash saved beside it. A state with
// no hash (written before it existed, or by an import) plans one update, which sends the configured secret.
func suppressIfClientSecretPresent(k, old, new string, d *schema.ResourceData) bool {
	if old == "" {
		return false
	}
	if _, keyPresent := d.GetOk("pgp_key"); keyPresent {
		return helpers.SecretMatchesHash(new, d.Get("client_secret_hash").(string))
	}
	return new == ""
}

// customizeGoogleDirectoryDiff marks the secret's hash as changing when the configured secret no longer matches it, so
// the plan says the hash is recomputed when the new secret is sent.
func customizeGoogleDirectoryDiff(d *schema.ResourceDiff, _ interface{}) error {
	if d.Id() == "" || d.Get("pgp_key").(string) == "" {
		return nil
	}
	hash, _ := d.GetChange("client_secret_hash")
	if helpers.SecretMatchesHash(d.Get("client_secret").(string), hash.(string)) {
		return nil
	}
	return d.SetNewComputed("client_secret_hash")
}
