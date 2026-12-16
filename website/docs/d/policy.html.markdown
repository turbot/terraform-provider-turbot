---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_policy_value"
nav:
  title: turbot_policy_value
---

# Data Source: turbot\_policy\_value

This data source can be used to fetch information about a specific policy
setting.

## Example Usage

A simple example to extract the value of a policy.

```hcl
data "turbot_policy_value" "example" {
  type     = "tmod:@turbot/aws-s3#/policy/types/bucketVersioning"
  resource = "arn:aws:s3:::my-test"
}

output "json" {
  value = data.turbot_policy_value.example.value
}
```

Here is another example wherein the value of a Turbot Guardrails policy is used to set another policy on a folder.

```hcl
data "turbot_policy_value" "example" {
  type     = "tmod:@turbot/aws-s3#/policy/types/bucketVersioning"
  resource = "arn:aws:s3:::my-test"
}

output "json" {
  value = data.turbot_policy_value.example.value
}

resource "turbot_folder" "parent" {
  parent      = "tmod:@turbot/turbot#/"
  title       = "Data Source"
  description = "Testing the policy data source of Turbot Guardrails"
}

resource "turbot_policy_setting" "test_policy" {
  resource   = turbot_folder.parent.id
  type       = "tmod:@turbot/aws-s3#/policy/types/bucketVersioning"
  value      = data.turbot_policy_value.example.value
  precedence = "RECOMMENDED"
}
```

A policy whose value is a list or an object is returned as JSON text. Use `jsondecode` to turn it back into a list or an object.

```hcl
data "turbot_policy_value" "approved_regions" {
  type     = "tmod:@turbot/aws#/policy/types/approvedRegionsDefault"
  resource = "arn:aws:::123456789012"
}

output "region_count" {
  value = length(jsondecode(data.turbot_policy_value.approved_regions.value))
}

output "regions" {
  value = jsondecode(data.turbot_policy_value.approved_regions.value)
}
```

## Argument Reference

* `type` - (Required) The unique identifier of the policy for which the value needs to be extracted.
* `resource` - (Required) The unique ID of the resource at the level of which the information needs to be fetched.


## Attributes Reference

* `value` - The value that the policy is set to, always a string. How each kind of value is returned:

  | Kind of value | Returned as | Example |
  |---|---|---|
  | Text | The text, as it is | `Enforce: Enabled` |
  | `true` or `false` | `true` or `false` | `true` |
  | A whole number | The number written with all its digits, not in exponent form (`1.2345678901e+10`) | `12345678901` |
  | Any other number | The number as before | `1.5` |
  | A list | JSON, which `jsondecode` reads back as the same list | `["a b","c"]` |
  | An object | JSON, which `jsondecode` reads back as the same object | `{"k":["v"]}` |
  | No value | An empty string | |

* `value_source` - The values for the policy derived from the template.
* `precedence` - The priority level of the policy.
* `state` - The final state of the set policy.
* `reason` - Message explaining the state of the set policy.
* `details` - Additional information regarding the set policy.
* `setting_id` - The unique id of the the policy setting.
