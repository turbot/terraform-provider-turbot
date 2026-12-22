package apiClient

var profileProperties = []interface{}{
	map[string]string{"parent": "turbot.parentId"},
	"title",
	"status",
	"displayName",
	"email",
	"givenName",
	"familyName",
	"directoryPoolId",
	"profileId",
	"middleName",
	"picture",
	"externalId",
	"lastLoginTimestamp",
}

// CreateProfile sends createProfile: Guardrails 5.61 refuses the generic createResource for a profile. The input is the
// one of CreateProfileInput: the directory the profile is made in, its status and its names.
func (client *Client) CreateProfile(input map[string]interface{}) (*Profile, error) {
	query := createProfileMutation(profileProperties)
	responseData := &ProfileResponse{}
	variables := map[string]interface{}{
		"input": input,
	}
	// execute api call
	if err := client.doRequest(query, variables, responseData); err != nil {
		return nil, client.handleCreateError(err, input, "profile")
	}
	return &responseData.Resource, nil
}

func (client *Client) ReadProfile(id string) (*Profile, error) {
	// create a map of the properties we want the graphql query to return

	query := readResourceQuery(profileProperties)
	responseData := &ProfileResponse{}

	// execute api call
	if err := client.doRequest(query, map[string]interface{}{"id": id}, responseData); err != nil {
		return nil, client.handleReadError(err, id, "profile")
	}
	return &responseData.Resource, nil
}

// UpdateProfile sends updateProfile, the input of UpdateProfileInput: the id and the arguments to change.
func (client *Client) UpdateProfile(input map[string]interface{}) (*Profile, error) {
	query := updateProfileMutation(profileProperties)
	responseData := &ProfileResponse{}
	variables := map[string]interface{}{
		"input": input,
	}
	// execute api call
	if err := client.doRequest(query, variables, responseData); err != nil {
		return nil, client.handleUpdateError(err, input, "profile")
	}
	return &responseData.Resource, nil
}

// DeleteProfile sends deleteProfile. It asks for Turbot/Owner, where the generic deleteResource asked for Turbot/Admin.
func (client *Client) DeleteProfile(id string) error {
	return client.deleteWithOwnMutation(deleteProfileMutation(), id, "profile")
}
