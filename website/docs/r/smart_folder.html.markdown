---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_smart_folder"
nav:
  title: turbot_smart_folder
---

# turbot\_smart\_folder

`Turbot Smart Folder` allows resources from across the hierarchy to be organized together as a group.

## Example Usage

**Creating Your First Smart Folder**

```hcl
resource "turbot_smart_folder" "folder" {
  parent  = "tmod:@turbot/turbot#/"
  title   = "My smart folder"
}
```

## Argument Reference

The following arguments are supported:

- `title` - (Required) Short display name for the smart folder.
- `akas` - (Optional) Unique identifier of the resource.
- `description` - (Optional) Brief description of the purpose and details of the smart folder. Cannot be removed once it is set: Guardrails ignores an empty value, so a plan that removes it is an error that names it. Set a new value instead.
- `filter` - (Optional) A query syntax to identify the resources onto which the smart folder will automatically get attached. Removing it clears it.
- `parent` - (Optional) The `id` or `aka` of the level at which the smart folder will be created. Defaults to `tmod:@turbot/turbot#/`. Cannot be changed once the smart folder exists: Guardrails has no way to update it, so a plan that changes it is an error and nothing is replaced, because replacing the smart folder deletes it. To use a new value, delete the smart folder and create a new one.

## Attributes Reference

In addition to all the arguments above, the following attributes are exported:

- `parent_akas` - A list of all `akas` for this smart folder’s parent resource.
- `id` - Unique identifier of the resource.

## Import

Smart Folders can be imported using the `id`. For example,

```
terraform import turbot_smart_folder.test 123456789012
```
