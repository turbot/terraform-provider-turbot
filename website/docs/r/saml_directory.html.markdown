---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_saml_directory"
nav:
  title: turbot_saml_directory
---

# turbot\_saml\_directory

The `Turbot SAML Directory` resource adds support for creating SAML directories. It is used to create and delete directory settings.

## Example Usage

**Creating Your First SAML Directory**

```hcl
resource "turbot_saml_directory" "my_saml_directory" {
  parent                  = "tmod:@turbot/turbot#/"
  profile_id_template     = "myemail@myorg.com"
  description             = "This is our first SAML Directory"
  entry_point             = "https://example.com/myapp/sso/saml"
  certificate             = "sample-certificate"
}
```

## Argument Reference

The following arguments are supported:

- `parent` - (Required) The `id` or `aka` of the level at which the SAML directory will be created.
- `title` - (Required) Short descriptive name for the saml directory. This appears as the saml directory name in the Turbot Guardrails Console.
- `description` - (Optional) Brief description of the purpose and details of the directory. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `entry_point` - (Required) Defines the identity provider single sign-on URL.
- `certificate` - (Required) The public key certificate ([base64-encoded](https://tools.ietf.org/html/rfc4648#section-4) ) which provides SAML entry point access
- `profile_id_template` - (Required) A template to generate profile id for users authenticated through this directory. For example, email id of the user. Cannot be changed once the directory exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing the directory deletes it. To use a new value, delete the directory and create a new one.
- `issuer` - (Optional) a URL that uniquely identifies your SAML identity provider. A refresh reads it back, so a change made outside Terraform shows in the next plan. Left out, it takes the value Guardrails holds and plans no change.
- `name_id_format` - (Optional) The name identifier format to request from the identity provider. Usually the Email Address is the accepted format.It accepts one of the two values - `UNSPECIFIED` and `EMAIL`. Defaults to `UNSPECIFIED`
- `sign_requests` - (Optional) Whether to sign authentication requests: `true` or `false`. If `true`, requests are signed with `signature_private_key` and `signature_algorithm`.
- `signature_private_key` - (Optional) Private key used to sign authentication requests, in multiline PEM format starting with -----BEGIN PRIVATE KEY-----. Guardrails stores the key as a secret and does not return it. Terraform therefore cannot detect a change to the key made outside Terraform, and removing the key from the configuration does not remove it from Guardrails.
- `signature_algorithm` - (Optional) The algorithm used to sign requests: `SHA1`, `SHA256` or `SHA512`. Defaults to `SHA1`.
- `allow_group_syncing` -  (Optional) Boolean value to indicate whether groups will be synchronized for SAML users. Defaults to `false`. Setting it back to `false` turns it off in Guardrails.
- `allow_idp_initiated_sso` -  (Optional) Boolean value to indicate whether directory allows IDP-initiated SSO. Defaults to `false`. Setting it back to `false` turns it off in Guardrails.
- `profile_groups_attribute` - (Optional) Attribute returning list of groups that a SAML user is a part of. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `group_filter` -  (Optional) Regular expression to filter out groups that are to be synced from SAML. Removing it clears it.
- `tags` - (Optional) User defined label for grouping resources. An update adds and changes tags, and removes one that the configuration no longer has.

## Attributes Reference

In addition to all the arguments above, the following attributes are PASSED :

- `id` - Unique identifier of the SAML directory.
- `parent_akas` - A list of all `akas` for the SAML directory's parent resource.
- `directory_type` - Type of the directory. For example, `saml`.
- `status` - Status of the SAML directory, which defaults to `Active`. Probable options are `Active`, `Inactive` and `New`.

## Permissions

Deleting the directory needs Turbot/Owner. The provider deletes a directory with Guardrails' own mutation for it, and the generic one it sent before asked for Turbot/Admin.

## Import

SAML Directories can be imported using the `id`. For example,

```
terraform import turbot_saml_directory.my_saml_directory 123456789012
```

Guardrails does not return `signature_private_key`, so it is not imported. If the configuration sets it, the first apply after the import writes the configured key.
