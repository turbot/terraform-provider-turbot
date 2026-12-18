---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_ldap_directory"
nav:
  title: turbot_ldap_directory
---

# turbot\_ldap\_directory

The `Turbot LDAP Directory` resource adds support for ldap directories. It is used to create, manage and delete directory settings.

## Example Usage

**Creating Your First LDAP Directory**

```hcl
resource "turbot_ldap_directory" "test" {
  parent                = "tmod:@turbot/turbot#/"
  title                 = "Microsoft Active Directory for LDAP testing"
  description           = "Microsoft Active Directory for LDAP testing"
  profile_id_template   = "{{profile.$source.mail}}"
  base                  = "dc=turbot,dc=com"
  distinguished_name    = "ldap directory"
  password              = "admin-user@turbot.com"
  url                   = "ldaps://10.84.52.83"
  tls_enabled           = false
  reject_unauthorized   = false
}
```

## Argument Reference

The following arguments are supported:

- `parent` - (Required) ID or `aka` of the parent resource. Cannot be changed once the directory exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing the directory deletes it. To use a new value, delete the directory and create a new one.
- `profile_id_template` - (Required) A template to generate profile id for users authenticated through a ldap directory. For example, email id of the user. Cannot be changed once the directory exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing the directory deletes it. To use a new value, delete the directory and create a new one.
- `password` - (Required) The password of the user specified in directory server.
- `title` - (Required) Short and descriptive name to help identify the directory server.
- `url` - (Required) The FQDN (fully qualified domain name) where the directory server is available. The FQDN also includes the protocol to be used for accessing the server.
- `base` - (Required) The BaseDN of all the requests that are sent to LDAP server. In order for your users and groups to be found in an application, they must be located underneath the base DN.
- `distinguished_name` - (Required) This is the username that Turbot Guardrails will use to authenticate with the directory server after connection has been established. Mostly referred to BindDN in LDAP.
- `tls_enabled` - (Required) TLS setting for the directory server makes sure which certificates should be accepted, rejects those are not signed by a trusted CA.(Boolean) Setting it to `false` turns it off in Guardrails.
- `reject_unauthorized` - (Required) When TLS connection is set up, if this is set to `true`, Turbot Guardrails will not verify the TLS certificate that it receives from the server.(Boolean) Setting it to `false` turns it off in Guardrails.
- `description` - (Optional) Brief description of the purpose and details of the directory. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `disabled_user_filter` - (Optional) The disabled user filter of the LDAP directory to connect to. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_object_filter` - (Optional) The filter string that lists all relevant groups in the LDAP server. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_profile_id_template` - (Optional) A template to generate the URN of the profile for groups retrieved from this directory. Cannot be changed once the directory exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing the directory deletes it. To use a new value, delete the directory and create a new one.
**Note**: The profile MUST be unique across all group profiles in Turbot Guardrails. However, it is possible to have multiple directories map its group to the same Group-Profile.
- `group_search_filter` - (Optional) The provided filter is Nunjucks rendered with `groupname` provided as a data parameter. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_sync_filter` - (Optional) Used to filter out groups of a user which Turbot Guardrails should sync. If not specified, Turbot Guardrails will create GroupProfiles for all groups of a user. Removing it clears it.
**Note**: The host must be resolvable reachable from the network where Turbot Guardrails is installed.
- `user_object_filter` - (Optional) The filter string that lists all users in the LDAP server. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_match_filter` - (Optional) This is overlaid on the `user_object_filter` to query for a specific user from the directory. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_search_filter` - (Optional) This is overlaid on the `user_object_filter` to query for a sublist of all users in the directory. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_search_attributes` - (Optional) This is a list of properties that will be requested from the LDAP server when requesting for a LDAP user object. The order of the list matters. Removing the argument, or setting it to `[]`, clears the list in Guardrails.
- `user_canonical_name_attribute` - (Optional) The attribute in the LDAP user object which contains the Canonical Name of the user. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_email_attribute` - (Optional) The attribute in the LDAP user object which contains the user's email address. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_display_name_attribute` - (Optional) The attribute in the LDAP user object which contains the user's name which will be displayed in Turbot Guardrails. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_given_name_attribute` - (Optional) The attribute in the LDAP user object which contains the user's Given Name. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `user_family_name_attribute` - (Optional) The attribute in the LDAP user object which contains the user's Family Name. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `tls_server_certificate` - (Optional) A valid and signed certificate from a trusted CA. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_member_of_attribute` - (Optional) The name of the attribute which the LDAP server uses to record group memberships of an object. This is essentially the inverse of `group_membership_attribute`. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_membership_attribute` - (Optional) The name of the attribute which the LDAP server uses to record membership against a group object. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `connectivity_test_filter` - (Optional) A filter string which will be used to test communication status with the LDAP server. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `disabled_group_filter` - (Optional) A filter string that when queried in the context of `group_object_filter` returns disabled groups. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `tags` - (Optional) Labels that can be used to manage, group, categorize, search, and save metadata for the directory. An update adds and changes tags, and removes one that the configuration no longer has.


In addition to all the arguments above, the following attributes are exported:

- `parent_akas` - A list of all `akas` for this directory's parent resource.
- `status` - Status of the ldap directory, which defaults to `NEW`. Valid options are `ACTIVE`, `INACTIVE` and `NEW`.
- `id` - Unique identifier of the ldap directory.

## Permissions

Deleting the directory needs Turbot/Owner. The provider deletes a directory with Guardrails' own mutation for it, and the generic one it sent before asked for Turbot/Admin.

## Import

ldap Directories can be imported using the `id`. For example,

```
terraform import turbot_ldap_directory.test 123456789012
```