---
layout: "turbot"
title: turbot
template: Documentation
page_title: "Turbot: turbot_profile"
nav:
  title: turbot_profile
---

# turbot_profile

The `Turbot Profile` resource adds support for creating user profiles. It is used to create, manage and delete profile settings.

The provider creates, updates and deletes a profile with Guardrails' own mutations for it (`createProfile`, `updateProfile` and `deleteProfile`). Guardrails 5.61 and later refuse the generic ones for a profile, and the profile's own mutations exist in every version from 5.55, so the provider needs no version check.

## Example Usage

### Creating Your First Profile

```hcl
resource "turbot_local_directory" "local" {
  parent              = "tmod:@turbot/turbot#/"
  title               = "Local directory"
  profile_id_template = "{{profile.email}}"
}

resource "turbot_profile" "admin" {
  parent              = turbot_local_directory.local.id
  title               = "Admin"
  display_name        = "Hoax"
  email               = "hoax@turbot.com"
  given_name          = "Hoax benjamin"
  family_name         = "Benjamin"
  profile_id          = "170759063660234"
  external_id         = "170759063660234"
}
```

## Argument Reference

The following arguments are supported:

- `display_name` - (Required) The display name of the profile.
- `email` - (Required) Email ID associated with the profile.
- `family_name` - (Required) Last name of the user associated with the profile.
- `given_name` - (Required) First name of the user associated with the profile.
- `parent` - (Required) The `aka` or `id` of the directory the profile is in. It must be a directory: Guardrails refuses the Turbot root. Cannot be changed once the profile exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing a profile deletes it and the grants it holds.
- `profile_id` - (Required) An unique identifier of the profile. Cannot be changed once the profile exists, for the same reason as `parent`. Creating a profile with a `profile_id` that the directory already has does not fail: Guardrails updates that profile and makes it Active.
- `title` - (Required) Name of the profile.
- `external_id` - (Optional) A link between the local directory and the profile. In a local directory it is required, and the profile has the aka `urn:turbot:turbot-iam:profile:externalId:<external id>`. Guardrails does not store it as a field, so a read returns none, and Terraform keeps the value in the configuration. Once Terraform holds one it cannot be changed or removed: a plan that does is an error. After an import, Terraform holds none, so setting it shows as a change; applying it puts the value into state and sends nothing to Guardrails.
- `picture` - (Optional) A valid URL which contains a picture which will be associated to the profile. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `status` - (Optional) Status of the profile, which defaults to `Active`. Valid options are `Active` and `Inactive`. Guardrails makes every new profile Active, so a new profile with `Inactive` is made inactive by a second call in the same apply.

**Note:** In case of a local directory, both the `profile_id` and `external_id` are required parameters.

## Attributes Reference

In addition to all the arguments above, the following attributes are exported:

- `id` - Unique identifier of the resource.
- `parent_akas` - A list of all `akas` for this Turbot Guardrails profiles's parent resource.
- `directory_pool_id` - Pool ID for the directory in the current resource. Allows grouping of related directories e.g. SAML for authentication and LDAP for AD searching.
- `last_login_timestamp` - The most recent login through the profile.
- `middle_name` - Middle name of the user associated with the profile.

`directory_pool_id`, `last_login_timestamp` and `middle_name` are set by Guardrails alone: the profile's mutations take none of them. A configuration that leaves them out plans no change. One that gives a value Guardrails does not hold, on a new profile or an existing one, is an error at plan time that names the argument; remove it from the configuration.

## Permissions

Creating, updating and deleting a profile needs Turbot/Owner. The generic mutations the provider sent before Guardrails 5.61 asked for Turbot/Admin.

## Import

Turbot Guardrails profiles can be imported using the `id`. For example,

```
terraform import turbot_profile.admin 123456789012
```
