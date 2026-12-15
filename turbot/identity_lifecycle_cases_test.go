package turbot

import "github.com/iancoleman/strcase"

// The nine resources that manage who can sign in and what they can do, and what each sends today.

const (
	lifecycleIdentityID    = "200"
	lifecycleIdentityAka   = "tmod:@turbot/turbot-iam#/profile/alice"
	lifecycleTypeID        = "300"
	lifecycleTypeAka       = "tmod:@turbot/turbot-iam#/permission/types/turbot"
	lifecycleLevelID       = "301"
	lifecycleLevelAka      = "tmod:@turbot/turbot-iam#/permission/levels/owner"
	lifecycleExistingGrant = "500"
)

// identityFixtures puts the objects a grant points at on the server: a profile, a permission type and level, and a
// grant a grant activation can activate.
func identityFixtures(f *fakeGuardrails) {
	for id, aka := range map[string]string{lifecycleIdentityID: lifecycleIdentityAka, lifecycleTypeID: lifecycleTypeAka, lifecycleLevelID: lifecycleLevelAka} {
		f.add(map[string]interface{}{"turbot": map[string]interface{}{"id": id, "akas": []interface{}{aka}}})
	}
	f.add(map[string]interface{}{
		"permissionTypeId":  lifecycleTypeID,
		"permissionLevelId": lifecycleLevelID,
		"turbot":            map[string]interface{}{"id": lifecycleExistingGrant, "profileId": lifecycleIdentityID, "resourceId": lifecycleParentID},
	})
}

// sent is a change whose new value reaches the top level of the update input, under the camel-case name of the argument.
func sent(arg string, value interface{}) lifecycleChange {
	return lifecycleChange{arg: arg, value: value, sent: strcase.ToLowerCamel(arg), want: value}
}

// sentData is a change whose new value reaches the data of the update input.
func sentData(arg string, value interface{}) lifecycleChange {
	return lifecycleChange{arg: arg, value: value, sent: "data." + strcase.ToLowerCamel(arg), want: value}
}

// unsent is a change the update does not carry.
func unsent(arg string, value interface{}) lifecycleChange {
	return lifecycleChange{arg: arg, value: value, notSent: true}
}

func lifecycleCases() []lifecycleCase {
	tags := map[string]interface{}{"team": "iam"}
	return []lifecycleCase{
		{
			resource: "turbot_profile",
			create:   "createResource", update: "updateResource", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "Alice", "profile_id": "alice@example.com", "display_name": "Alice A",
				"given_name": "Alice", "family_name": "Anders", "email": "alice@example.com", "directory_pool_id": "pool",
				"external_id": "ext-1", "last_login_timestamp": "2024-01-01T00:00:00Z", "middle_name": "M", "picture": "https://example.com/a.png",
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "type": "tmod:@turbot/turbot-iam#/resource/types/profile",
				"data": map[string]interface{}{
					"title": "Alice", "status": "Active", "displayName": "Alice A", "givenName": "Alice", "familyName": "Anders",
					"email": "alice@example.com", "directoryPoolId": "pool", "profileId": "alice@example.com", "middleName": "M",
					"picture": "https://example.com/a.png", "externalId": "ext-1", "lastLoginTimestamp": "2024-01-01T00:00:00Z",
				},
			},
			changes: []lifecycleChange{
				sentData("title", "Alice 2"), sentData("display_name", "Alice B"), sentData("given_name", "Alicia"),
				sentData("family_name", "Andersen"), sentData("email", "alice2@example.com"), sentData("directory_pool_id", "pool2"),
				sentData("external_id", "ext-2"), sentData("last_login_timestamp", "2024-02-01T00:00:00Z"), sentData("middle_name", "N"),
				sentData("picture", "https://example.com/b.png"), sentData("status", "Inactive"),
				// profile_id is left out of an update, so changing it plans an update that changes nothing.
				unsent("profile_id", "alice2@example.com"),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID,
				"data": map[string]interface{}{
					"title": "Alice 2", "status": "Inactive", "displayName": "Alice B", "givenName": "Alicia", "familyName": "Andersen",
					"email": "alice2@example.com", "directoryPoolId": "pool2", "middleName": "N",
					"picture": "https://example.com/b.png", "externalId": "ext-2", "lastLoginTimestamp": "2024-02-01T00:00:00Z",
				},
			},
			// directory_pool_id is sent and stored, but a read does not set it.
			notRead: []string{"directory_pool_id"},
		},
		{
			resource: "turbot_local_directory",
			create:   "createLocalDirectory", update: "updateLocalDirectory", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "dir", "profile_id_template": "{{profile.email}}", "description": "d", "tags": tags,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "dir", "profileIdTemplate": "{{profile.email}}", "description": "d",
				"tags": tags, "status": "ACTIVE",
			},
			changes: []lifecycleChange{
				sent("title", "dir2"), sent("description", "d2"),
				// profile_id_template and tags are left out of an update.
				unsent("profile_id_template", "{{profile.username}}"), unsent("tags", map[string]interface{}{"team": "ops"}),
			},
			updateInput: map[string]interface{}{"parent": lifecycleParentID, "title": "dir2", "description": "d2"},
		},
	}
}
