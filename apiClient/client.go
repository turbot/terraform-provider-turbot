package apiClient

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/machinebox/graphql"
	"github.com/mitchellh/go-homedir"
	errorsHandler "github.com/turbot/terraform-provider-turbot/errors"
	"github.com/turbot/terraform-provider-turbot/helpers"
	"gopkg.in/yaml.v2"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// DefaultRequestTimeout bounds a single GraphQL request when the provider does not configure one.
// Deliberately generous: Guardrails harvest and control operations can legitimately run for
// minutes, and a too-tight default would break working configs by cancelling a slow-but-healthy
// call. It exists to stop an indefinitely-hung connection, not to enforce a latency SLA.
const DefaultRequestTimeout = 15 * time.Minute

// Turbot API Client
type Client struct {
	AccessKey string
	SecretKey string
	Graphql   *graphql.Client
	// RequestTimeout bounds every doRequest. Zero means no deadline; CreateClient installs
	// DefaultRequestTimeout when the config leaves it unset.
	RequestTimeout time.Duration

	// inputFields remembers what introspection said about each input type: see InputFields.
	inputFields inputFieldCache

	// notificationsPreview remembers whether the Notifications preview is on: see
	// NotificationsPreviewEnabled.
	notificationsPreview featureFlagCache
}

func CreateClient(config ClientConfig) (*Client, error) {
	credentials, err := GetCredentials(config)
	if err != nil {
		return nil, fmt.Errorf("failed to get credentials, error: %s", err.Error())
	}
	timeout := config.RequestTimeout
	if timeout <= 0 {
		timeout = DefaultRequestTimeout
	}
	return &Client{
		AccessKey:      credentials.AccessKey,
		SecretKey:      credentials.SecretKey,
		Graphql:        graphql.NewClient(credentials.Workspace),
		RequestTimeout: timeout,
	}, nil
}

func GetCredentials(config ClientConfig) (ClientCredentials, error) {
	credentials, err := getCredentialsByPrecedence(config)
	if err != nil {
		return ClientCredentials{}, err
	}
	if !CredentialsSet(credentials) {
		return ClientCredentials{}, errors.New("failed to get credentials")
	}
	// update workspace url
	credentials.Workspace, err = BuildApiUrl(credentials.Workspace)
	if err != nil {
		return ClientCredentials{}, err
	}
	return credentials, nil
}

/*
Each value is looked up on its own, and a value set in the provider block always wins for the
argument it sets. What the block leaves out comes from the first of these that has it:

 1. the profile named in the block (`profile`)
 2. the environment ({TURBOT_ACCESS_KEY, TURBOT_SECRET_KEY} and TURBOT_WORKSPACE)
 3. the profile in TURBOT_PROFILE, else the profile called "default"

The access key and the secret key always come from the same source. A block that sets only one
of them is an error. The environment is a source of keys only when it holds both.
*/
func getCredentialsByPrecedence(config ClientConfig) (ClientCredentials, error) {
	credentials := config.Credentials
	blockWorkspace := credentials.Workspace
	if (credentials.AccessKey == "") != (credentials.SecretKey == "") {
		missing, given := "secret_key", "access_key"
		if credentials.AccessKey == "" {
			missing, given = "access_key", "secret_key"
		}
		return ClientCredentials{}, fmt.Errorf("the provider block sets %s but not %s: set both, or neither", given, missing)
	}

	// the keys, when the block has none
	if credentials.AccessKey == "" {
		var err error
		credentials, err = getKeysFromSource(config, blockWorkspace)
		if err != nil {
			return ClientCredentials{}, err
		}
		// the block's workspace wins over the one the source holds
		if blockWorkspace != "" {
			credentials.Workspace = blockWorkspace
		}
	}

	// the workspace, when neither the block nor the keys' source gave one
	if credentials.Workspace == "" {
		workspace, err := getWorkspaceFromSource(config)
		if err != nil {
			return ClientCredentials{}, err
		}
		credentials.Workspace = workspace
	}
	return credentials, nil
}

// getKeysFromSource finds the access key and the secret key together, from one source: the
// profile named in the block, else the environment, else the profile in TURBOT_PROFILE or the
// default one. blockWorkspace is the workspace the block sets, if any. When it is empty, the
// environment is used only if it holds a workspace too, and the default profile must hold one. A
// profile named in the block need not: a workspace it lacks is found by getWorkspaceFromSource.
func getKeysFromSource(config ClientConfig, blockWorkspace string) (ClientCredentials, error) {
	needWorkspace := blockWorkspace == ""
	if len(config.Profile) != 0 {
		// a workspace the profile lacks is looked up next, by getWorkspaceFromSource
		return getProfileCredentials(config, config.Profile, true, false)
	}
	env := getCredentialsFromEnv()
	if len(env.AccessKey) != 0 && len(env.SecretKey) != 0 && (!needWorkspace || len(env.Workspace) != 0) {
		return env, nil
	}
	return getProfileCredentials(config, os.Getenv("TURBOT_PROFILE"), true, needWorkspace)
}

// getWorkspaceFromSource finds the workspace when the block has none and the keys' source gave
// none: the profile named in the block, if it holds one, else the environment, else the profile in
// TURBOT_PROFILE or the default one.
func getWorkspaceFromSource(config ClientConfig) (string, error) {
	if len(config.Profile) != 0 {
		profile, err := getProfileCredentials(config, config.Profile, false, false)
		if err != nil {
			return "", err
		}
		if len(profile.Workspace) != 0 {
			return profile.Workspace, nil
		}
	}
	if workspace := os.Getenv("TURBOT_WORKSPACE"); len(workspace) != 0 {
		return workspace, nil
	}
	profile, err := getProfileCredentials(config, os.Getenv("TURBOT_PROFILE"), false, true)
	if err != nil {
		return "", fmt.Errorf("no workspace: it is not set in the provider block, the profile, or TURBOT_WORKSPACE, and the default profile has none: %s", err.Error())
	}
	return profile.Workspace, nil
}

func getCredentialsFromEnv() ClientCredentials {
	return ClientCredentials{
		AccessKey: os.Getenv("TURBOT_ACCESS_KEY"),
		SecretKey: os.Getenv("TURBOT_SECRET_KEY"),
		Workspace: os.Getenv("TURBOT_WORKSPACE"),
	}
}

func getProfileCredentials(config ClientConfig, profile string, needKeys, needWorkspace bool) (ClientCredentials, error) {
	credentialsPath, err := getCredentialsPath(config)
	if err != nil {
		return ClientCredentials{}, err
	}
	return loadProfile(credentialsPath, profile, needKeys, needWorkspace)
}

func getCredentialsPath(config ClientConfig) (string, error) {
	var err error
	credentialsPath := config.CredentialsPath
	if len(credentialsPath) == 0 {
		credentialsPath = os.Getenv("TURBOT_SHARED_CREDENTIALS_FILE")
	}
	// if no credentials path was specified, use ~/.turbot/credentials
	if len(credentialsPath) == 0 {
		credentialsPath = filepath.Join(userHomeDir(), ".config", "turbot", "credentials.yml")
	} else {
		credentialsPath, err = homedir.Expand(credentialsPath)
		if err != nil {
			return "", err
		}
	}
	return credentialsPath, err
}

// convert workspace into a fully formed api url
func BuildApiUrl(rawWorkspace string) (string, error) {

	// acceptable forms of workspace are:
	// bananaman-turbot.putney
	// bananaman-turbot.putney.turbot.io
	// bananaman-turbot.putney.turbot.io/
	// bananaman-turbot.putney.turbot.io/api/v5
	// bananaman-turbot.putney.turbot.io/api/v5/
	// https://bananaman-turbot.putney.turbot.io
	// https://bananaman-turbot.putney.turbot.io/api/v5

	workspace := strings.TrimSuffix(rawWorkspace, "/")

	// check for "https://"' prefix
	if !strings.HasPrefix(workspace, "https://") {
		workspace = "https://" + workspace
	}
	u, err := url.Parse(workspace)
	if err != nil {
		return "", fmt.Errorf("failed to create client - could not parse workspace url %s, error %s", rawWorkspace, err.Error())
	}
	if u.Path == "invalid" {
		return "", fmt.Errorf("failed to create client - could not parse workspace url '%s'", rawWorkspace)
	}

	if u.Path != "" {
		apiVersionRegex := regexp.MustCompile(`\/api\/v[0-9]+$|latest$`)
		if !apiVersionRegex.Match([]byte(u.Path)) {
			return "", fmt.Errorf("invalid workspace %s", workspace)
		}
		u.Path = path.Join(u.Path, "graphql")
	} else {
		u.Path = "/api/latest/graphql"
	}

	baseUrl := u.String()
	return baseUrl, nil
}

func CredentialsSet(credentials ClientCredentials) bool {
	return len(credentials.AccessKey) != 0 && len(credentials.SecretKey) != 0 && len(credentials.Workspace) != 0
}

// Validate checks if the API workspace URL and credentials are valid.
func (client *Client) Validate() error {
	query, responseObject := validationQuery()
	err := client.doRequest(query, nil, &responseObject)
	if err == nil && !responseObject.isValid() {
		err = errors.New("authorisation failed. Verify workspace, access_key and secret_access_key have been set correctly")
	}
	return err
}

// UserHomeDir returns the home directory for the user the process is running under.
func userHomeDir() string {
	if runtime.GOOS == "windows" { // Windows
		return os.Getenv("USERPROFILE")
	}

	// *nix
	return os.Getenv("HOME")
}

// loadProfile reads one profile of the credentials file. It must hold both keys when needKeys is
// set, and a workspace when needWorkspace is set.
func loadProfile(credentialsPath, profile string, needKeys, needWorkspace bool) (ClientCredentials, error) {
	// if no profile specified, use default
	if len(profile) == 0 {
		profile = "default"
	}
	yamlFile, err := os.ReadFile(credentialsPath)
	if err != nil {
		return ClientCredentials{}, err
	}

	var credentialsMap = map[string]ClientCredentials{}
	err = yaml.Unmarshal(yamlFile, &credentialsMap)
	if err != nil {
		return ClientCredentials{}, fmt.Errorf("Failed to unmarshal credentials file %s: %v", credentialsPath, err)
	}
	credentials, found := credentialsMap[profile]
	if !found || (needKeys && (len(credentials.AccessKey) == 0 || len(credentials.SecretKey) == 0)) || (needWorkspace && len(credentials.Workspace) == 0) {
		return ClientCredentials{}, fmt.Errorf("failed to load all credentials for profile %s from credentials file %s", profile, credentialsPath)
	}

	return credentials, nil
}

func basicAuthHeader(username, password string) string {
	auth := username + ":" + password
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(auth))
}

func (client *Client) BuildPropertiesFromUpdateSchema(resourceId string, properties []interface{}) ([]interface{}, error) {
	getResourceQuery := getResourceTypeIdQuery()
	responseData := &ResourceResponse{}
	// execute api call
	if err := client.doRequest(getResourceQuery, map[string]interface{}{"id": resourceId}, &responseData); err != nil {
		return nil, fmt.Errorf("error reading resource type id: %s", err.Error())
	}

	resourceTypeId := responseData.Resource.Turbot.ResourceTypeId

	query := readResourceQuery(properties)
	response := &ResourceSchema{}
	// execute api call
	if err := client.doRequest(query, map[string]interface{}{"id": resourceTypeId}, &response); err != nil {
		return nil, fmt.Errorf("error reading resource type id: %s", err.Error())
	}

	if response.Resource.UpdateSchema == nil {
		return nil, nil
	}

	var m = response.Resource.UpdateSchema.(map[string]interface{})
	var excluded []interface{}
	if value, ok := m["allOf"]; ok {
		for _, schema := range value.([]interface{}) {
			if res, ok := schema.(map[string]interface{}); ok {
				if res["type"] == "object" {
					// loop to flatten interface, so we will not get this structure - [[id1,id2],[id3,id4]]
					for _, element := range helpers.GetNullProperties(res) {
						excluded = append(excluded, element)
					}
				}
			}
		}
	}
	return excluded, nil
}

// execute graphql request
func (client *Client) doRequest(query string, vars map[string]interface{}, responseData interface{}) error {
	// make a request
	req := graphql.NewRequest(query)

	// set any variables
	if vars != nil {
		for k, v := range vars {
			req.Var(k, v)
		}
	}

	// set header fields
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Authorization", basicAuthHeader(client.AccessKey, client.SecretKey))

	// Bound every request with a deadline. Without one, a hung connection hangs the whole apply
	// indefinitely - and since attachment writes now serialise per target (see
	// smart_folder_attachment.go), a hung call also holds that target's lock and stalls every
	// sibling write. A zero timeout means "no deadline"; CreateClient installs a default so a
	// client built through the provider is always bounded, but a hand-built Client (e.g. in tests)
	// opts in explicitly.
	ctx := context.Background()
	if client.RequestTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, client.RequestTimeout)
		defer cancel()
	}

	// run it and capture the response
	if err := client.Graphql.Run(ctx, req, &responseData); err != nil {
		err = errorsHandler.BuildErrorMessage(err)
		return err
	}
	return nil
}

func (client *Client) handleCreateError(err error, input map[string]interface{}, resourceType string) error {
	parent := input["parent"]
	if errorsHandler.NotFoundError(err) {
		return errors.New(fmt.Sprintf("error creating %s: parent resource not found: %s", resourceType, parent))
	}
	return errors.New(fmt.Sprintf("error creating %s: %s ", resourceType, err.Error()))
}

func (client *Client) handleReadError(err error, resource string, resourceType string) error {
	if errorsHandler.NotFoundError(err) {
		return errors.New(fmt.Sprintf("error reading %s: resource not found: %s", resourceType, resource))
	}
	return errors.New(fmt.Sprintf("error reading %s: %s ", resourceType, err.Error()))
}

func (client *Client) handleUpdateError(err error, input map[string]interface{}, resourceType string) error {
	resource := input["id"]
	if errorsHandler.NotFoundError(err) {
		return errors.New(fmt.Sprintf("error updating %s: resource not found: %s", resourceType, resource))
	}
	return errors.New(fmt.Sprintf("error updating %s: %s ", resourceType, err.Error()))
}
