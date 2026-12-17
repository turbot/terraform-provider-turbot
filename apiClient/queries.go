package apiClient

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/blang/semver"
)

// NOTE: we do not use a fragment for resource metadata as we just request the full turbot property
// using turbot: get(path:"turbot")
// This is because we saw errors returning null for the turbot property for a non existent resource
// TODO fix this to use a fragment

func turbotPolicyMetadataFragment(prefix string) string {
	return applyPrefix(prefix, `turbot {
	id
	parentId
	akas
	tags
}`)
}

func turbotGrantMetadataFragment(prefix string) string {
	return applyPrefix(prefix,
		`turbot {
	id
	profileId
	resourceId
}`)
}

func turbotActiveGrantMetadataFragment(prefix string) string {
	return applyPrefix(prefix, `turbot {
	id
	grantId
	resourceId
}`)
}

// add the given prefix to each line of the multi-line inputString
func applyPrefix(prefix, inputString string) string {
	return strings.Replace(inputString, "\n", "\n"+prefix, -1)
}

// validation
func validationQuery() (string, ValidationResponse) {
	query := `{
	schema: __schema {
		queryType {
			name
		}
	}
}`

	return query, ValidationResponse{}
}

// policySetting
func createPolicySettingMutation() string {
	return `mutation CreatePolicySetting($input: CreatePolicySettingInput!) {
	policySetting: createPolicySetting(input: $input ) {
		type {
			uri
		}
		value: secretValue
		valueSource: secretValueSource
		template
		precedence
		templateInput
		input
		note
		validFromTimestamp
		validToTimestamp
		turbot {
		  id
		}
	}
}`

}

// The id is passed as a GraphQL variable, never interpolated into the document. Interpolating a
// caller-supplied identifier into a string literal lets a value containing a double quote escape
// the literal and append attacker-chosen GraphQL, executed with the provider's credentials (see
// TestReadBuildersDoNotInterpolateIdentifier). policySetting.id is a nullable ID; a non-null
// variable is assignable to it.
func readPolicySettingQuery() string {
	return `query ReadPolicySetting($id: ID!) {
policySetting(id: $id) {
	type {
		uri
	}
	value: secretValue
	valueSource: secretValueSource
	template
	default
	precedence
	templateInput
	input
	note
	validFromTimestamp
	validToTimestamp
	turbot {
		id
		resourceId
	}
}
}`
}

// readPolicySettingWithoutSecretsQuery is the fallback shape for ReadPolicySetting.
//
// The primary query aliases `value: secretValue` and `valueSource: secretValueSource`, and
// Guardrails guards those two FIELDS with their own permission check — Turbot/Admin at the
// resource the setting is made on (Turbot/Owner at the Turbot root for SECRET-level policy
// types) — regardless of whether the policy type actually holds a secret. An identity that is
// allowed to read the setting itself (Turbot/Metadata or above) is therefore Forbidden the
// moment the query mentions secretValue. For non-secret policy types the plain `value` and
// `valueSource` fields return identical data with no Admin requirement (verified live against
// a workspace), so on a Forbidden the caller retries with this document. `type { secret
// secretLevel }` lets the caller refuse — with an actionable error — a setting whose policy
// type genuinely is secret, rather than silently storing a value the identity cannot decrypt.
//
// The id is passed as a GraphQL variable, never interpolated — see readPolicySettingQuery.
func readPolicySettingWithoutSecretsQuery() string {
	return `query ReadPolicySettingWithoutSecrets($id: ID!) {
policySetting(id: $id) {
	type {
		uri
		secret
		secretLevel
	}
	value
	valueSource
	template
	default
	precedence
	templateInput
	input
	note
	validFromTimestamp
	validToTimestamp
	turbot {
		id
		resourceId
	}
}
}`
}

func updatePolicySettingMutation() string {
	return `mutation UpdatePolicySetting($input: UpdatePolicySettingInput!) {
	policySetting: updatePolicySetting(input: $input ) {
		type {
			uri
		}
		value: secretValue
		valueSource: secretValueSource
		template
		precedence
		templateInput
		input
		note
		validFromTimestamp
		validToTimestamp
		turbot {
			id
		}
	}
}`

}

func deletePolicySettingMutation() string {
	return `mutation DeletePolicySetting($input: DeletePolicySettingInput!) {
	policySetting: deletePolicySetting(input: $input ) {
		value: secretValue
		valueSource: secretValueSource
		template
		precedence
		templateInput
		input
		note
		validFromTimestamp
		validToTimestamp
		turbot {
			id
		}
	}
}`
}

// The filter is passed as a GraphQL variable (built by the caller from config values), never
// interpolated into the document - policyType and resource are both config-reachable. Building the
// filter string in Go and passing it as data keeps a value containing a double quote from escaping
// the query. See TestNoBuilderInterpolatesIntoQuotedArg.
func findPolicySettingQuery() string {
	return `query FindPolicySetting($filter: [String!]) {
  policySettings: policySettingList(filter: $filter) {
    items {
      	value: secretValue
		valueSource: secretValueSource
		template
		precedence
		templateInput
		input
		note
		validFromTimestamp
		validToTimestamp
		turbot {
			id
		}
    }
  }
}
`
}

// findPolicySettingWithoutSecretsQuery is the fallback shape for FindPolicySetting — the same
// document minus the secretValue/secretValueSource aliases, for the same reason as
// readPolicySettingWithoutSecretsQuery: requesting those fields on any matched item demands
// Turbot/Admin at the item's target resource, even for non-secret policy types.
//
// Unlike the read fallback this document does not select the policy type's secret markers,
// because this path does not refuse a secret type. Its only caller checks whether a setting
// already EXISTS, and for a secret type the plain value field carries the secret reference
// {"secret": {"id": "..."}} — not the value, but non-nil, which is all an existence check needs.
// No part of this result reaches Terraform state. (The read fallback stores its result, so there
// the reference has to be refused rather than written.)
//
// The filter is passed as a GraphQL variable — see findPolicySettingQuery.
func findPolicySettingWithoutSecretsQuery() string {
	return `query FindPolicySettingWithoutSecrets($filter: [String!]) {
  policySettings: policySettingList(filter: $filter) {
    items {
      	value
		valueSource
		template
		precedence
		templateInput
		input
		note
		validFromTimestamp
		validToTimestamp
		turbot {
			id
		}
    }
  }
}
`
}

// policy value
//
// uri and resourceId are passed as GraphQL variables, never interpolated - both are config-reachable
// (turbot_policy_value data source). uri is a nullable String, resourceId a nullable ID (confirmed by
// introspection). See TestNoBuilderInterpolatesIntoQuotedArg.
func readPolicyValueQuery() string {
	return `query ReadPolicyValue($uri: String, $resourceId: ID) {
	policyValue(uri: $uri, resourceId: $resourceId){
		value: secretValue
		secretValue
		precedence
		state
		reason
		details
		setting {
			valueSource
			turbot {
				id
			}
		}
		turbot {
			id
		}
	}
}
`
}

// The filter is passed as a GraphQL variable (built by the caller from the config-reachable
// policyTypeUri), never interpolated. policyTypes.filter is [String!] (confirmed by introspection).
// See TestNoBuilderInterpolatesIntoQuotedArg.
func findPolicyTypeQuery() string {
	return `query FindPolicyType($filter: [String!]) {
  policyTypes: policyTypes(filter: $filter) {
    items {
		modUri
		turbot {
			id
		}
    }
  }
}
`
}

// watch
func createWatchMutation() string {
	return fmt.Sprintf(`mutation CreateWatch($input: CreateWatchInput!) {
		watch: createWatch(input: $input) {
			description
			filters
			handler
			turbot {
				id
				resourceId
				favoriteId
			}
		}
	}`)
}

func readWatchQuery() string {
	return `query ReadWatch($id: ID!) {
		watch(id: $id) {
			description
			filters
			handler
			turbot {
				id
				resourceId
				favoriteId
			}
		}
	}`
}

func updateWatchMutation() string {
	return fmt.Sprintf(`mutation UpdateWatch($input: UpdateWatchInput!) {
		updateWatch(input: $input) {
			description
			filters
			handler
			turbot {
				id
				resourceId
				favoriteId
			}
		}
	}`)
}

func deleteWatchMutation() string {
	return `mutation DeleteMyWatch($id: ID!) {
		deleteWatch(input: {id: $id}) {
			handler
			filters
		}
	}
	`
}

// smart folder
// filter and description are removed for a workaround, will be removed after a Core change.
func createSmartFolderMutation() string {
	return `mutation CreateSmartFolder($input: CreateSmartFolderInput!) {
		smartFolder: createSmartFolder(input: $input) {
			turbot {
				id
				parentId
				akas
				title
			}
		}
	}`
}

func readSmartFolderQuery() string {
	return `query ReadSmartFolder($id: ID!) {
	smartFolder: resource(id: $id) {
		title: get(path:"turbot.title")
		description: get(path:"description")
		filters: get(path:"filters")
		parent:	get(path:"turbot.parentId")
		turbot: get(path:"turbot")
	}
}`
}

func updateSmartFolderMutation() string {
	return `mutation UpdateSmartFolder($input: UpdateSmartFolderInput!) {
		smartFolder: updateSmartFolder(input: $input) {
			turbot {
				id
				parentId
				akas
			}
		}
	}`
}

func deleteSmartFolderMutation() string {
	return `mutation DeleteSmartFolder($id: ID!) {
		smartFolder: deleteSmartFolder(input: {id: $id}) {
			turbot {
				id
			}
		}
	}`
}

func createSmartFolderAttachmentMutation() string {
	return `mutation AttachSmartFolder($input: AttachSmartFolderInput!) {
		attachSmartFolders(input: $input) {
			turbot {
				id
			}
		}
	}`
}

func detachSmartFolderAttachment() string {
	return `mutation DetachSmartFolder($input: DetachSmartFolderInput!) {
		detachSmartFolder: detachSmartFolders(input: $input) {
    		turbot {
				id
			}
  		}
	}`
}

// mod
func installModMutation() string {
	return `mutation InstallMod($input: InstallModInput!) {
	mod: installMod(input: $input) {
		turbot {
			id
			parentId
			akas
		}
		build
	}
}`
}

func readModQuery() string {
	return `query ReadMod($id: ID!) {
	mod: resource(id: $id) {
		uri: get(path: "turbot.akas.0")
		parent: get(path: "turbot.parentId")
		version: get(path: "version")
	}
}`
}

func uninstallModMutation() string {
	return `mutation UninstallMod($input: UninstallModInput!) {
	uninstallMod(input: $input) {
		success
	}
}`
}

// orgName and modName are passed as GraphQL variables, never interpolated - both are reachable from
// turbot_mod config via getLatestCompatibleVersion. See TestNoBuilderInterpolatesIntoQuotedArg.
func modVersionsQuery() string {
	return `query ModVersions($orgName: String, $modName: String) {
	versions: modVersionList(orgName: $orgName, modName: $modName) {
		items {
			status
			version
		}
	}
}`
}

// resource
func createResourceMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation CreateResource($input: CreateResourceInput!) {
	resource: createResource(input: $input) {
%s
		turbot: get(path:"turbot")
	}
}`, buildResourceProperties(properties))
}

func updateResourceMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation UpdateResource($input: UpdateResourceInput!) {
 	resource: updateResource(input: $input) {
%s
		turbot: get(path:"turbot")
	}
}`, buildResourceProperties(properties))
}

func putResourceMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation PutResource($input: PutResourceInput!) {
 	resource: putResource(input: $input) {
%s
		turbot: get(path:"turbot")
	}
}`, buildResourceProperties(properties))
}

func deleteResourceMutation() string {
	return `mutation DeleteResource($input: DeleteResourceInput!) {
 	resource: deleteResource(input: $input) {
		turbot: get(path:"turbot")
	}
}`
}

// support properties array of Interface
//
// The id is a GraphQL variable ($id), never interpolated. Only the property selection - built
// internally by buildResourceProperties from a fixed list, never from caller input - is
// interpolated. See TestReadBuildersDoNotInterpolateIdentifier.
func readResourceQuery(properties []interface{}) string {
	return fmt.Sprintf(`query ReadResource($id: ID!) {
	resource(id: $id) {
		type {
			uri
		}
%s
		turbot: get(path:"turbot")
  	}
}`, buildResourceProperties(properties))
}

func getResourceTypeIdQuery() string {
	return `query GetResourceTypeId($id: ID!) {
	resource(id: $id) {
		turbot {
			resourceTypeId
		}
  	}
}`
}

// The filter is passed as a GraphQL variable (config-reachable via turbot_shadow_resource), never
// interpolated. resourceList.filter is [String!]. Only the property selection - built internally
// from a caller-supplied field-name map, never from a config identifier - is interpolated into
// get(path:"..."). See TestNoBuilderInterpolatesIntoQuotedArg.
func readResourceListQuery(properties map[string]string) string {
	var propertiesString bytes.Buffer
	if properties != nil {
		for alias, propertyPath := range properties {
			propertiesString.WriteString(fmt.Sprintf("\t\t\t%s: get(path: \"%s\")\n", alias, propertyPath))
		}
	}
	return fmt.Sprintf(`query ReadResourceList($filter: [String!]) {
	resourceList(filter: $filter) {
		items{
%s
			turbot: get(path:"turbot")
		}
	}
}`, propertiesString.String())
}

func readFullResourceQuery() string {
	return `query ReadFullResource($id: ID!) {
  resource(id: $id) {
	type {
		uri
	}
    data
    turbot: get(path:"turbot")
  }
}`
}

// google directory read query
func readGoogleDirectoryQuery() string {
	return `query ReadGoogleDirectory($id: ID!) {
	directory: resource(id: $id) {
		title:             	get(path:"title")
		parent:            	get(path:"turbot.parentId")
		description:       	get(path:"description")
		status:            	get(path:"status")
		directoryType:     	get(path:"directoryType")
		profileIdTemplate: 	get(path:"profileIdTemplate")
		clientID:          	get(path:"clientID")
		poolId:            	get(path:"poolId")
		groupIdTemplate:   	get(path:"groupIdTemplate")
		loginNameTemplate: 	get(path:"loginNameTemplate")
		hostedDomain:       get(path:"hostedDomain")
		turbot: 			get(path:"turbot")
	}
}`
}

// grant
// The id is a GraphQL variable; only the metadata fragment (a fixed internal selection) is
// interpolated. See TestReadBuildersDoNotInterpolateIdentifier.
func readGrantQuery() string {
	return fmt.Sprintf(`query ReadGrant($id: ID!) {
	grant: grant(id: $id) {
		permissionTypeId
		permissionLevelId
		%s
	}
  }`, turbotGrantMetadataFragment("\t\t"))
}

func createGrantMutation() string {
	return fmt.Sprintf(`mutation CreateGrant($input: CreateGrantInput!) {
	grants: createGrant(input: $input) {
%s
	}
}`, turbotGrantMetadataFragment("\t\t\t"))
}

func deleteGrantMutation() string {
	return fmt.Sprintf(`mutation DeleteGrant($input: DeleteGrantInput!) {
 	grant: deleteGrant(input: $input) {
%s
	}
}`, turbotGrantMetadataFragment("\t\t\t"))
}

// active grant
func readActiveGrantQuery() string {
	return fmt.Sprintf(`query ReadActiveGrant($id: ID!) {
	activeGrant: activeGrant(id: $id){
%s
	}
}`, turbotActiveGrantMetadataFragment("\t\t"))
}

func activateGrantMutation() string {
	return fmt.Sprintf(`mutation ActivateGrant($input: ActivateGrantInput!) {
	grantActivate: activateGrant(input: $input) {
%s
	}
}`, turbotActiveGrantMetadataFragment("\t\t\t"))
}

func deactivateGrantMutation() string {
	return fmt.Sprintf(`mutation DeactivateGrant($input: DeactivateGrantInput!) {
	deactivateGrant(input: $input) {
%s
	}
}`, turbotActiveGrantMetadataFragment("\t\t\t"))
}

// turbot directory
func createTurbotDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createTurbotDirectory($input: CreateTurbotDirectoryInput!) {
 	 	resource: createTurbotDirectory(input: $input){
%s
    	turbot : get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateTurbotDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateTurbotDirectory($input: UpdateTurbotDirectoryInput!) {
  		resource: updateTurbotDirectory(input: $input){
%s
		turbot : get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func buildResourceProperties(resourceProperties []interface{}) string {
	var propertiesString bytes.Buffer
	if resourceProperties != nil {
		for _, propertyPath := range resourceProperties {
			property, ok := propertyPath.(map[string]string)
			if ok {
				for alias, property := range property {
					propertiesString.WriteString(fmt.Sprintf("\t\t\t%s: get(path: \"%s\")\n", alias, property))
				}
			} else {
				propertiesString.WriteString(fmt.Sprintf("\t\t\t%s: get(path: \"%s\")\n", propertyPath, propertyPath))
			}

		}
	}
	return propertiesString.String()
}

// local directory
func createLocalDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createLocalDirectory($input: CreateLocalDirectoryInput!) {
 	 	resource: createLocalDirectory(input: $input){
%s
    	turbot : get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateLocalDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateLocalDirectory($input: UpdateLocalDirectoryInput!) {
  		resource: updateLocalDirectory(input: $input){
%s
		turbot : get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

// google directory
func createGoogleDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createGoogleDirectory($input: CreateGoogleDirectoryInput!) {
  		resource: createGoogleDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateGoogleDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateGoogleDirectory($input: UpdateGoogleDirectoryInput!) {
  		resource: updateGoogleDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

// saml directory
func createSamlDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createSamlDirectory($input: CreateSamlDirectoryInput!) {
  		resource: createSamlDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateSamlDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateSamlDirectory($input: UpdateSamlDirectoryInput!) {
  		resource: updateSamlDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

// control
func readControlQuery(args string) string {
	return fmt.Sprintf(`{
control(%s){
	type{
		uri
	}
	state
	mute
	reason
	details
	turbot {
		id
		resourceId
	}
}
}`, args)
}

func muteControlMutation() string {
	return `mutation MuteControl($input: MuteControlInput!) {
		muteControl: muteControl(input: $input) {
			mute
			type {
				uri
			}
			state
			turbot {
				id
				resourceId
			}
		}
	}`
}

func unMuteControlMutation() string {
	return `mutation UnmuteControl($input: UnmuteControlInput!) {
		unmuteControl: unmuteControl(input: $input) {
			mute
			type {
				uri
			}	
			state
			turbot {
				id
				resourceId
			}
		}
	}`
}

// group profile
func createGroupProfileMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createGroupProfile($input: CreateGroupProfileInput!) {
  		resource: createGroupProfile(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateGroupProfileMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateGroupProfile($input: UpdateGroupProfileInput!) {
  		resource: updateGroupProfile(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func deleteGroupProfileMutation() string {
	return fmt.Sprintf(`mutation deleteGroupProfile($input: DeleteGroupProfileInput!) {
  		resource: deleteGroupProfile(input: $input){
    	turbot:get(path:"turbot")
  }
}`)
}

// ldap directory
func createLdapDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createLdapDirectory($input: CreateLdapDirectoryInput!) {
  		resource: createLdapDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateLdapDirectoryMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateLdapDirectory($input: UpdateLdapDirectoryInput!) {
  		resource: updateLdapDirectory(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func deleteLdapDirectory() string {
	return `mutation deleteLdapDirectory($input: DeleteLdapDirectoryInput!) {
  		resource: deleteLdapDirectory(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

// The other directories and a profile are deleted with their own mutations too. Guardrails 5.61 refuses the generic
// createResource and updateResource for a profile, and takes deleteResource for them but asks for Turbot/Admin where its
// own mutations ask for Turbot/Owner.
func deleteGoogleDirectoryMutation() string {
	return `mutation deleteGoogleDirectory($input: DeleteGoogleDirectoryInput!) {
  		resource: deleteGoogleDirectory(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

func deleteLocalDirectoryMutation() string {
	return `mutation deleteLocalDirectory($input: DeleteLocalDirectoryInput!) {
  		resource: deleteLocalDirectory(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

func deleteSamlDirectoryMutation() string {
	return `mutation deleteSamlDirectory($input: DeleteSamlDirectoryInput!) {
  		resource: deleteSamlDirectory(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

func deleteTurbotDirectoryMutation() string {
	return `mutation deleteTurbotDirectory($input: DeleteTurbotDirectoryInput!) {
  		resource: deleteTurbotDirectory(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

// profile
func createProfileMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation createProfile($input: CreateProfileInput!) {
  		resource: createProfile(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func updateProfileMutation(properties []interface{}) string {
	return fmt.Sprintf(`mutation updateProfile($input: UpdateProfileInput!) {
  		resource: updateProfile(input: $input){
%s
    	turbot:get(path:"turbot")
  }
}`, buildResourceProperties(properties))
}

func deleteProfileMutation() string {
	return `mutation deleteProfile($input: DeleteProfileInput!) {
  		resource: deleteProfile(input: $input){
    	turbot:get(path:"turbot")
  }
}`
}

// get turbot workspace version
func (client *Client) GetTurbotWorkspaceVersion() (*semver.Version, error) {
	query := readPolicyValueQuery()
	responseData := &PolicyValueResponse{}
	variables := map[string]interface{}{
		"uri":        "tmod:@turbot/turbot#/policy/types/workspaceVersion",
		"resourceId": "tmod:@turbot/turbot#/",
	}
	// execute api call
	if err := client.doRequest(query, variables, responseData); err != nil {
		return nil, fmt.Errorf("error reading policy value: %s", err.Error())
	}
	// convert interface {} to string
	versionValue := fmt.Sprintf("%v", responseData.PolicyValue.Value)
	// convert version value to semver value
	version, err := semver.New(versionValue)
	if err != nil {
		return nil, fmt.Errorf("error reading guardrails workspace version value: %s", err.Error())
	}
	return version, nil
}

// readPolicyPackIdentityQuery resolves a policy pack by id or aka.
//
// Uses `policyPack(id:)` rather than `resource(id:)` on purpose: policy packs live at the
// Turbot root by default, and `resource(id:)` on a pack requires a grant wherever it sits.
// `policyPack(id:)` is the query the Guardrails console uses and is authorized for an identity
// holding permissions only on the attachment target. It accepts either a numeric id or an aka.
//
// The identifier is passed as a GraphQL variable rather than interpolated, matching what every
// mutation in this client already does. Interpolating it would let a config-supplied value
// containing a double quote escape the string literal and append arbitrary GraphQL, executed with
// the provider's credentials.
func readPolicyPackIdentityQuery() string {
	return `query ReadPolicyPackIdentity($id: ID!) {
	policyPack(id: $id) {
		turbot {
			id
			akas
		}
	}
}`
}

// readAttachedPolicyPacksQuery lists the policy packs attached to a resource, read from the
// resource side so it only needs permissions on that resource. Accepts a numeric id or an aka,
// passed as a GraphQL variable - see readPolicyPackIdentityQuery.
func readAttachedPolicyPacksQuery() string {
	// notFound: RETURN_NULL makes a missing target arrive as `resource: null` instead of an error,
	// while "all other errors are returned" per the schema. That lets Exists distinguish "the target
	// is gone" from "the read failed" by response SHAPE, rather than by matching error text - see
	// ErrTargetNotFound.
	return `query ReadAttachedPolicyPacks($id: ID!) {
	resource(id: $id, options: {notFound: RETURN_NULL}) {
		attachedSmartFolders {
			paging {
				next
			}
			items {
				turbot {
					id
					akas
				}
			}
		}
	}
}`
}

func createTypedFilterMutation() string {
	return `mutation CreateTypedFilter($input: CreateTypedFilterInput!) {
	typedFilter: createTypedFilter(input: $input) {
		title
		filter
		type
		turbot {
			id
			akas
		}
	}
}`
}

// notFound: RETURN_NULL makes a missing filter arrive as `typedFilter: null` instead of an error, so
// "gone" is decided by the response shape and never by error text.
func readTypedFilterQuery() string {
	return `query ReadTypedFilter($id: ID!) {
	typedFilter(id: $id, options: {notFound: RETURN_NULL}) {
		title
		description
		filter
		type
		turbot {
			id
			akas
			tags
		}
	}
}`
}

func updateTypedFilterMutation() string {
	return `mutation UpdateTypedFilter($input: UpdateTypedFilterInput!) {
	typedFilter: updateTypedFilter(input: $input) {
		turbot {
			id
		}
	}
}`
}

func deleteTypedFilterMutation() string {
	return `mutation DeleteTypedFilter($id: ID!) {
	typedFilter: deleteTypedFilter(input: {id: $id}) {
		turbot {
			id
		}
	}
}`
}

func createGuardrailMutation() string {
	return `mutation CreateGuardrail($input: CreateGuardrailInput!) {
	guardrail: createGuardrail(input: $input) {
		turbot {
			id
		}
	}
}`
}

const guardrailTypeFields = `uri
		policyTypes {
			items {
				uri
				schema
				defaultTemplate
				defaultTemplateInput
			}
		}`

// guardrail(id:) answers the id of any resource, returning a non-guardrail with a null type, so
// the type is selected here and its absence read as not found. `data` is a Scalar that Guardrails
// 5.61 has too: it holds the guardrail's resourceTypes where the server's API has them, and its
// notificationPlanId where it has notification plans. `severity` is selected only where the server
// has it: Guardrails 5.61 has no such field, and asking for it would fail the read.
func readGuardrailQuery(withSeverity bool) string {
	severity := ""
	if withSeverity {
		severity = "\n\t\tseverity"
	}
	return `query ReadGuardrail($id: ID!) {
	guardrail(id: $id, options: {notFound: RETURN_NULL}) {
		title
		description
		gracePeriod
		accountFilter
		accountFilterId
		resourceFilter
		resourceFilterId` + severity + `
		data
		type {
		` + guardrailTypeFields + `
		}
		settings {
			items {
				type {
					uri
				}
				value
				valueSource
				isCalculated
				template
				templateInput
			}
		}
		turbot {
			id
			akas
			tags
		}
	}
}`
}

// inputFieldsQuery asks which fields an input type has. The type name is a variable, never
// interpolated.
func inputFieldsQuery() string {
	return `query InputFields($name: String!) {
	type: __type(name: $name) {
		inputFields {
			name
		}
	}
}`
}

func readGuardrailTypeQuery() string {
	return `query ReadGuardrailType($id: ID!) {
	guardrailType(id: $id, options: {notFound: RETURN_NULL}) {
		` + guardrailTypeFields + `
	}
}`
}

func updateGuardrailMutation() string {
	return `mutation UpdateGuardrail($input: UpdateGuardrailInput!) {
	guardrail: updateGuardrail(input: $input) {
		turbot {
			id
		}
	}
}`
}

func deleteGuardrailMutation() string {
	return `mutation DeleteGuardrail($id: ID!) {
	guardrail: deleteGuardrail(input: {id: $id}) {
		turbot {
			id
		}
	}
}`
}

const notificationPlanFields = `id
		title
		description
		kind
		isDefault
		builtIn
		akas
		rules
		reminders`

const notificationTemplateFields = `id
		title
		description
		kind
		sender
		subject
		body
		isDefault
		shipped
		akas`

// featureFlagQuery reads one feature flag. The flag id is a variable, never interpolated.
func featureFlagQuery() string {
	return `query FeatureFlag($flagId: String!) {
	featureFlag(flagId: $flagId) {
		enabled
	}
}`
}

func createNotificationPlanMutation() string {
	return `mutation CreateNotificationPlan($input: CreateNotificationPlanInput!) {
	plan: createNotificationPlan(input: $input) {
		id
	}
}`
}

// notFound: RETURN_NULL makes a missing plan arrive as `plan: null`, so "gone" is decided by the
// response shape and never by error text.
func readNotificationPlanQuery() string {
	return `query ReadNotificationPlan($id: ID!) {
	plan: notificationPlan(id: $id, options: {notFound: RETURN_NULL}) {
		` + notificationPlanFields + `
	}
}`
}

func listNotificationPlansQuery() string {
	return `query ListNotificationPlans($paging: String) {
	plans: notificationPlans(paging: $paging) {
		paging {
			next
		}
		items {
			` + notificationPlanFields + `
		}
	}
}`
}

func updateNotificationPlanMutation() string {
	return `mutation UpdateNotificationPlan($input: UpdateNotificationPlanInput!) {
	plan: updateNotificationPlan(input: $input) {
		id
	}
}`
}

func deleteNotificationPlanMutation() string {
	return `mutation DeleteNotificationPlan($id: ID!) {
	plan: deleteNotificationPlan(input: {id: $id}) {
		id
	}
}`
}

func makeNotificationPlanDefaultMutation() string {
	return `mutation MakeNotificationPlanDefault($id: ID!) {
	plan: makeNotificationPlanDefault(input: {id: $id}) {
		id
		isDefault
	}
}`
}

func createNotificationTemplateMutation() string {
	return `mutation CreateNotificationTemplate($input: CreateNotificationTemplateInput!) {
	template: createNotificationTemplate(input: $input) {
		id
	}
}`
}

func readNotificationTemplateQuery() string {
	return `query ReadNotificationTemplate($id: ID!) {
	template: notificationTemplate(id: $id, options: {notFound: RETURN_NULL}) {
		` + notificationTemplateFields + `
	}
}`
}

func listNotificationTemplatesQuery() string {
	return `query ListNotificationTemplates($paging: String) {
	templates: notificationTemplates(paging: $paging) {
		paging {
			next
		}
		items {
			` + notificationTemplateFields + `
		}
	}
}`
}

func updateNotificationTemplateMutation() string {
	return `mutation UpdateNotificationTemplate($input: UpdateNotificationTemplateInput!) {
	template: updateNotificationTemplate(input: $input) {
		id
	}
}`
}

func deleteNotificationTemplateMutation() string {
	return `mutation DeleteNotificationTemplate($id: ID!) {
	template: deleteNotificationTemplate(input: {id: $id}) {
		id
	}
}`
}

func makeNotificationTemplateDefaultMutation() string {
	return `mutation MakeNotificationTemplateDefault($id: ID!) {
	template: makeNotificationTemplateDefault(input: {id: $id}) {
		id
		isDefault
	}
}`
}

func createExemptionMutation() string {
	return `mutation CreateExemption($input: CreateExemptionInput!) {
	exemption: createExemption(input: $input) {
		turbot {
			id
		}
	}
}`
}

// notFound: RETURN_NULL makes a missing exemption, or an id that is not one, arrive as
// `exemption: null`, so "gone" is decided by the response shape and never by error text. The
// exemption's guardrails come a page at a time: $paging is the `next` of the page before. Nothing
// here is newer than Guardrails 5.61: the chosen notification plan is read from `data`, never from
// `notificationPlan`, which 5.61 lacks.
func readExemptionQuery() string {
	return `query ReadExemption($id: ID!, $paging: String) {
	exemption(id: $id, options: {notFound: RETURN_NULL}) {
		title
		description
		resourceFilter
		resourceFilterId
		effect
		reason
		expires
		data
		turbot {
			id
			akas
			tags
		}
		guardrails(paging: $paging) {
			paging {
				next
			}
			items {
				turbot {
					id
				}
			}
		}
	}
}`
}

func updateExemptionMutation() string {
	return `mutation UpdateExemption($input: UpdateExemptionInput!) {
	exemption: updateExemption(input: $input) {
		turbot {
			id
		}
	}
}`
}

func deleteExemptionMutation() string {
	return `mutation DeleteExemption($id: ID!) {
	exemption: deleteExemption(input: {id: $id}) {
		turbot {
			id
		}
	}
}`
}
