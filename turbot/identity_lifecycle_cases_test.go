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

// mergedTags is a change of tags that Guardrails merges: the new ones are sent, and a key the configuration dropped is
// sent as null, which is how Guardrails removes it.
func mergedTags(dropped string, now map[string]interface{}) lifecycleChange {
	want := map[string]interface{}{dropped: nil}
	for key, value := range now {
		want[key] = value
	}
	return lifecycleChange{arg: "tags", value: now, sent: "tags", want: want}
}

func identityLifecycleCases() []lifecycleCase {
	tags := map[string]interface{}{"team": "iam"}
	moreTags := map[string]interface{}{"env": "prod"}
	return []lifecycleCase{
		{
			resource: "turbot_profile",
			create:   "createProfile", update: "updateProfile", delete: "deleteProfile", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "Alice", "profile_id": "alice@example.com", "display_name": "Alice A",
				"given_name": "Alice", "family_name": "Anders", "email": "alice@example.com", "external_id": "ext-1",
				"picture": "https://example.com/a.png",
			},
			// createProfile takes the directory as directory, and a status in the enum.
			createInput: map[string]interface{}{
				"directory": lifecycleParentAka, "status": "ACTIVE", "title": "Alice", "profileId": "alice@example.com",
				"displayName": "Alice A", "givenName": "Alice", "familyName": "Anders", "email": "alice@example.com",
				"externalId": "ext-1", "picture": "https://example.com/a.png",
			},
			changes: []lifecycleChange{
				sent("title", "Alice 2"), sent("display_name", "Alice B"), sent("given_name", "Alicia"),
				sent("family_name", "Andersen"), sent("email", "alice2@example.com"), sent("picture", "https://example.com/b.png"),
				{arg: "status", value: "Inactive", sent: "status", want: "INACTIVE"},
			},
			updateInput: map[string]interface{}{
				"title": "Alice 2", "status": "INACTIVE", "displayName": "Alice B", "givenName": "Alicia", "familyName": "Andersen",
				"email": "alice2@example.com", "picture": "https://example.com/b.png",
			},
			// Guardrails has no field to update the directory, the profile id or the external id with, and Terraform holds
			// the external id it was given (resource_turbot_profile_fake_test.go: an imported profile takes the configured one).
			refused: map[string]interface{}{
				"parent": "tmod:@turbot/turbot#/other", "profile_id": "alice2@example.com", "external_id": "ext-2",
			},
			unremovable: []string{"picture"},
			// Guardrails stores no external id, so an import cannot bring it back.
			notRead: []string{"external_id"},
			skip: map[string]string{
				"middle_name":          "set by Guardrails alone: no mutation takes it, so setting it is refused at plan time (resource_turbot_profile_fake_test.go)",
				"directory_pool_id":    "set by Guardrails alone: no mutation takes it, so setting it is refused at plan time (resource_turbot_profile_fake_test.go)",
				"last_login_timestamp": "set by Guardrails alone: no mutation takes it, so setting it is refused at plan time (resource_turbot_profile_fake_test.go)",
			},
		},
		{
			resource: "turbot_local_directory",
			create:   "createLocalDirectory", update: "updateLocalDirectory", delete: "deleteLocalDirectory", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "dir", "profile_id_template": "{{profile.email}}", "description": "d", "tags": tags,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "dir", "profileIdTemplate": "{{profile.email}}", "description": "d",
				"tags": tags, "status": "ACTIVE",
			},
			changes: []lifecycleChange{
				sent("title", "dir2"), sent("description", "d2"), mergedTags("team", moreTags),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "title": "dir2", "description": "d2", "tags": map[string]interface{}{"team": nil, "env": "prod"},
			},
			// Guardrails has no field to update the profile id template with.
			refused:     map[string]interface{}{"profile_id_template": "{{profile.username}}"},
			unremovable: []string{"description"},
		},
		{
			resource: "turbot_google_directory",
			create:   "createGoogleDirectory", update: "updateGoogleDirectory", delete: "deleteGoogleDirectory", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "google", "profile_id_template": "profileemail", "client_id": "client.apps.example.com",
				"client_secret": "google-secret-value", "description": "d", "hosted_name": "example.com", "tags": tags,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "google", "profileIdTemplate": "profileemail", "clientId": "client.apps.example.com",
				"clientSecret": "google-secret-value", "description": "d", "hostedDomain": "example.com", "tags": tags, "status": "ACTIVE",
			},
			changes: []lifecycleChange{
				sent("title", "google 2"), sent("description", "d2"), sent("client_id", "client2.apps.example.com"),
				sent("client_secret", "google-secret-two"),
				{arg: "hosted_name", value: "example.org", sent: "hostedDomain", want: "example.org"},
				mergedTags("team", moreTags),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "title": "google 2", "clientId": "client2.apps.example.com", "clientSecret": "google-secret-two",
				"description": "d2", "hostedDomain": "example.org", "tags": map[string]interface{}{"team": nil, "env": "prod"},
			},
			// Guardrails has no field to update the profile id template with.
			refused:     map[string]interface{}{"profile_id_template": "profileusername"},
			unremovable: []string{"description", "hosted_name"},
			replace:     map[string]interface{}{"pgp_key": "keybase:someone"},
			secrets:     map[string]string{"client_secret": "google-secret-value"},
			notRead:     []string{"client_secret"},
			skip: map[string]string{
				"pool_id":             "deprecated: never sent",
				"group_id_template":   "deprecated: never sent",
				"login_name_template": "deprecated: never sent",
			},
		},
		{
			resource: "turbot_ldap_directory",
			create:   "createLdapDirectory", update: "updateLdapDirectory", delete: "deleteLdapDirectory", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "ldap", "profile_id_template": "{{profile.email}}", "distinguished_name": "CN=Turbot",
				"password": "ldap-password-value", "url": "ldaps://ldap.example.com", "base": "dc=example,dc=com",
				"tls_enabled": false, "reject_unauthorized": true, "description": "d", "group_profile_id_template": "{{group.cn}}",
				"disabled_user_filter": "f1", "user_search_filter": "f2", "group_object_filter": "f3", "group_search_filter": "f4",
				"group_sync_filter": "f5", "user_object_filter": "f6", "user_match_filter": "f7", "user_canonical_name_attribute": "a1",
				"user_email_attribute": "a2", "user_display_name_attribute": "a3", "user_given_name_attribute": "a4",
				"user_family_name_attribute": "a5", "tls_server_certificate": "cert", "group_member_of_attribute": "a6",
				"group_membership_attribute": "a7", "connectivity_test_filter": "f8", "disabled_group_filter": "f9", "tags": tags,
				"user_search_attributes": []interface{}{"cn", "mail"},
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "ldap", "profileIdTemplate": "{{profile.email}}", "distinguishedName": "CN=Turbot",
				"password": "ldap-password-value", "url": "ldaps://ldap.example.com", "base": "dc=example,dc=com",
				"tlsEnabled": false, "rejectUnauthorized": true, "description": "d", "groupProfileIdTemplate": "{{group.cn}}",
				"disabledUserFilter": "f1", "userSearchFilter": "f2", "groupObjectFilter": "f3", "groupSearchFilter": "f4",
				"groupSyncFilter": "f5", "userObjectFilter": "f6", "userMatchFilter": "f7", "userCanonicalNameAttribute": "a1",
				"userEmailAttribute": "a2", "userDisplayNameAttribute": "a3", "userGivenNameAttribute": "a4",
				"userFamilyNameAttribute": "a5", "tlsServerCertificate": "cert", "groupMemberOfAttribute": "a6",
				"groupMembershipAttribute": "a7", "connectivityTestFilter": "f8", "disabledGroupFilter": "f9", "tags": tags, "status": "NEW",
				"userSearchAttributes": []interface{}{"cn", "mail"},
			},
			changes: []lifecycleChange{
				sent("title", "ldap 2"), sent("description", "d2"), sent("url", "ldaps://ldap2.example.com"), sent("base", "dc=example,dc=org"),
				sent("distinguished_name", "CN=Other"), sent("password", "ldap-password-two"), sent("disabled_user_filter", "g1"),
				sent("user_search_filter", "g2"), sent("group_object_filter", "g3"), sent("group_search_filter", "g4"),
				sent("group_sync_filter", "g5"), sent("user_object_filter", "g6"), sent("user_match_filter", "g7"),
				sent("user_canonical_name_attribute", "b1"), sent("user_email_attribute", "b2"), sent("user_display_name_attribute", "b3"),
				sent("user_given_name_attribute", "b4"), sent("user_family_name_attribute", "b5"), sent("tls_server_certificate", "cert2"),
				sent("group_member_of_attribute", "b6"), sent("group_membership_attribute", "b7"), sent("connectivity_test_filter", "g8"),
				sent("disabled_group_filter", "g9"), mergedTags("team", moreTags), sent("tls_enabled", true),
				// A new list, in another order.
				sent("user_search_attributes", []interface{}{"uid", "mail", "cn"}),
				// A Boolean set to false reaches Guardrails, and so does true again.
				sent("reject_unauthorized", false), sent("tls_enabled", false), sent("tls_enabled", true), sent("reject_unauthorized", true),
			},
			updateInput: map[string]interface{}{
				"title": "ldap 2", "description": "d2", "url": "ldaps://ldap2.example.com", "base": "dc=example,dc=org",
				"distinguishedName": "CN=Other", "password": "ldap-password-two", "disabledUserFilter": "g1", "userSearchFilter": "g2",
				"groupObjectFilter": "g3", "groupSearchFilter": "g4", "groupSyncFilter": "g5", "userObjectFilter": "g6",
				"userMatchFilter": "g7", "userCanonicalNameAttribute": "b1", "userEmailAttribute": "b2", "userDisplayNameAttribute": "b3",
				"userGivenNameAttribute": "b4", "userFamilyNameAttribute": "b5", "tlsServerCertificate": "cert2",
				"groupMemberOfAttribute": "b6", "groupMembershipAttribute": "b7", "connectivityTestFilter": "g8", "disabledGroupFilter": "g9",
				"tags": moreTags, "tlsEnabled": true, "rejectUnauthorized": true, "userSearchAttributes": []interface{}{"uid", "mail", "cn"},
			},
			// Guardrails has no field to update the parent, the profile id template or the group profile id template with.
			refused: map[string]interface{}{
				"parent": lifecycleOtherParentAka, "profile_id_template": "{{profile.username}}", "group_profile_id_template": "{{group.name}}",
			},
			removals: []lifecycleRemoval{{arg: "group_sync_filter", sent: "groupSyncFilter", want: ""}},
			unremovable: []string{
				"description", "tls_server_certificate", "connectivity_test_filter", "disabled_group_filter", "disabled_user_filter",
				"group_member_of_attribute", "group_membership_attribute", "group_object_filter", "group_search_filter",
				"user_canonical_name_attribute", "user_display_name_attribute", "user_email_attribute", "user_family_name_attribute",
				"user_given_name_attribute", "user_match_filter", "user_object_filter", "user_search_filter",
			},
			secrets: map[string]string{"password": "ldap-password-value"},
			notRead: []string{"password"},
		},
		{
			resource: "turbot_saml_directory",
			create:   "createSamlDirectory", update: "updateSamlDirectory", delete: "deleteSamlDirectory", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "saml", "description": "d", "entry_point": "https://idp.example.com/sso",
				"certificate": "CERT", "profile_id_template": "{{profile.email}}", "issuer": "https://idp.example.com",
				"sign_requests": "true", "signature_algorithm": "SHA256", "signature_private_key": "saml-key-value",
				"allow_group_syncing": true, "allow_idp_initiated_sso": true, "profile_groups_attribute": "groups", "group_filter": "g1",
				"pool_id": "pool-1", "tags": tags,
				"required_signed_authentication_response": true, "required_signed_assertion_response": true, "strict_audience_validation": true,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "saml", "description": "d", "status": "ACTIVE", "entryPoint": "https://idp.example.com/sso",
				"certificate": "CERT", "profileIdTemplate": "{{profile.email}}", "issuer": "https://idp.example.com",
				"nameIdFormat": "UNSPECIFIED", "signRequests": true, "signatureAlgorithm": "SHA256", "signaturePrivateKey": "saml-key-value",
				"allowGroupSyncing": true, "allowIdpInitiatedSso": true, "profileGroupsAttribute": "groups", "groupFilter": "g1", "tags": tags,
				"requiredSignedAuthenticationResponse": true, "requiredSignedAssertionResponse": true, "strictAudienceValidation": true,
			},
			changes: []lifecycleChange{
				sent("title", "saml 2"), sent("description", "d2"), sent("entry_point", "https://idp2.example.com/sso"), sent("certificate", "CERT2"),
				sent("issuer", "https://idp2.example.com"), sent("name_id_format", "EMAIL"),
				{arg: "sign_requests", value: "false", sent: "signRequests", want: false},
				sent("signature_algorithm", "SHA512"), sent("signature_private_key", "saml-key-two"), sent("profile_groups_attribute", "groups2"),
				sent("group_filter", "g2"), mergedTags("team", moreTags),
				// A Boolean set to false reaches Guardrails, and so does true again.
				sent("allow_group_syncing", false), sent("allow_idp_initiated_sso", false),
				sent("allow_group_syncing", true), sent("allow_idp_initiated_sso", true),
				// The three response checks: each is turned off and on again, false included, and each update sends only
				// the one that changed (the last update below carries none of them).
				sent("required_signed_authentication_response", false), sent("required_signed_assertion_response", false),
				sent("strict_audience_validation", false), sent("required_signed_authentication_response", true),
				sent("required_signed_assertion_response", true), sent("strict_audience_validation", true),
				// pool_id is deprecated: a change to it plans an update, and Guardrails has no such input to send it to. It is
				// never read back, so the state keeps the new value and the plan settles.
				{arg: "pool_id", value: "pool-2", notSent: true, settles: true},
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "title": "saml 2", "description": "d2", "status": "ACTIVE", "entryPoint": "https://idp2.example.com/sso",
				"certificate": "CERT2", "issuer": "https://idp2.example.com", "nameIdFormat": "EMAIL", "signRequests": false,
				"signatureAlgorithm": "SHA512", "signaturePrivateKey": "saml-key-two", "profileGroupsAttribute": "groups2", "groupFilter": "g2",
				"allowGroupSyncing": true, "allowIdpInitiatedSso": true, "tags": moreTags,
			},
			// Guardrails has no field to update the profile id template with.
			refused:     map[string]interface{}{"profile_id_template": "{{profile.username}}"},
			removals:    []lifecycleRemoval{{arg: "group_filter", sent: "groupFilter", want: ""}},
			unremovable: []string{"description", "profile_groups_attribute"},
			secrets:     map[string]string{"signature_private_key": "saml-key-value"},
			// pool_id is set in the configuration and never sent.
			notRead: []string{"signature_private_key", "pool_id"},
			skip: map[string]string{
				"group_id_template": "deprecated: never sent",
			},
		},
		{
			resource: "turbot_turbot_directory",
			create:   "createTurbotDirectory", update: "updateTurbotDirectory", delete: "deleteTurbotDirectory", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "turbot", "profile_id_template": "{{profile.email}}", "server": "https://turbot.example.com",
				"description": "d", "tags": tags,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "turbot", "profileIdTemplate": "{{profile.email}}", "server": "https://turbot.example.com",
				"description": "d", "tags": tags, "status": "ACTIVE",
			},
			changes: []lifecycleChange{
				sent("title", "turbot 2"), sent("description", "d2"), mergedTags("team", moreTags),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "title": "turbot 2", "description": "d2", "status": "ACTIVE", "tags": map[string]interface{}{"team": nil, "env": "prod"},
			},
			// Guardrails has no field to update the profile id template or the server with.
			refused:     map[string]interface{}{"profile_id_template": "{{profile.username}}", "server": "https://turbot2.example.com"},
			unremovable: []string{"description"},
		},
		{
			resource: "turbot_local_directory_user",
			create:   "createResource", update: "updateResource", delete: "deleteResource", deleteKey: "id",
			config: map[string]interface{}{
				"parent": lifecycleParentAka, "title": "Kai", "email": "kai@example.com", "display_name": "Kai D", "given_name": "Kai",
				"middle_name": "M", "family_name": "Daguerre", "picture": "https://example.com/k.png", "tags": tags,
			},
			createInput: map[string]interface{}{
				"parent": lifecycleParentAka, "type": "tmod:@turbot/turbot-iam#/resource/types/localDirectoryUser", "tags": tags,
				"data": map[string]interface{}{
					"title": "Kai", "email": "kai@example.com", "status": "Active", "displayName": "Kai D", "givenName": "Kai",
					"middleName": "M", "familyName": "Daguerre", "picture": "https://example.com/k.png",
				},
			},
			changes: []lifecycleChange{
				sentData("title", "Kai 2"), sentData("email", "kai2@example.com"), sentData("display_name", "Kai E"), sentData("given_name", "Kay"),
				sentData("middle_name", "N"), sentData("family_name", "Daguere"), sentData("picture", "https://example.com/k2.png"),
				sent("tags", map[string]interface{}{"team": "ops"}),
			},
			updateInput: map[string]interface{}{
				"parent": lifecycleParentID, "tags": map[string]interface{}{"team": "ops"},
				"data": map[string]interface{}{
					"title": "Kai 2", "email": "kai2@example.com", "status": "Active", "displayName": "Kai E", "givenName": "Kay",
					"middleName": "N", "familyName": "Daguere", "picture": "https://example.com/k2.png",
				},
			},
			unremovable: []string{"given_name", "middle_name", "family_name", "picture"},
		},
		{
			resource: "turbot_grant",
			create:   "createGrant", delete: "deleteGrant", deleteKey: "id",
			fixtures: identityFixtures,
			config: map[string]interface{}{
				"identity": lifecycleIdentityID, "type": lifecycleTypeAka, "level": lifecycleLevelAka, "resource": lifecycleParentAka,
			},
			createInput: map[string]interface{}{
				"identity": lifecycleIdentityID, "type": lifecycleTypeAka, "level": lifecycleLevelAka, "resource": lifecycleParentAka,
			},
			replace: map[string]interface{}{
				"identity": "201", "type": "tmod:@turbot/turbot-iam#/permission/types/other",
				"level": "tmod:@turbot/turbot-iam#/permission/levels/other", "resource": "tmod:@turbot/turbot#/other",
			},
			// The state of a create holds the akas the configuration gave, and an import holds the ids Guardrails keeps.
			// The two plan as equal because each aka is in the akas stored beside the argument.
			importIgnore: []string{"identity", "type", "level", "resource"},
			afterImport: map[string]string{
				"identity": lifecycleIdentityID, "type": lifecycleTypeID, "level": lifecycleLevelID, "resource": lifecycleParentID,
			},
		},
		{
			resource: "turbot_grant_activation",
			create:   "activateGrant", delete: "deactivateGrant", deleteKey: "activation",
			fixtures: identityFixtures,
			config:   map[string]interface{}{"grant": lifecycleExistingGrant, "resource": lifecycleParentAka},
			createInput: map[string]interface{}{
				"grant": lifecycleExistingGrant, "resource": lifecycleParentAka,
			},
			replace: map[string]interface{}{"grant": "501", "resource": "tmod:@turbot/turbot#/other"},
		},
	}
}
