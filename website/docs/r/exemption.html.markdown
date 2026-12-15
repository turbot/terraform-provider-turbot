---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_exemption"
nav:
  title: turbot_exemption
---

# turbot\_exemption

`Turbot Exemption` excuses known resources from one or more guardrails. On the resources its filter matches, it lowers the phase of the guardrails it names, with a reason and an optional end date. One exemption can name several guardrails and belongs to none of them. Deleting an exemption changes no guardrail.

Exemptions need Guardrails 5.61 or later, with exemptions on in the workspace (feature flag `GUARDRAILS`). `notification_plan_id` needs Guardrails 5.63 or later with the Notifications preview (feature flag `NOTIFICATIONS_V2`) on; on an older server, or with the preview off, a configuration that sets it stops at `terraform plan` with a message that says which. An exemption without it works on 5.61.

## Example Usage

**An exemption by filter text, until the end of March**

```hcl
resource "turbot_exemption" "legacy_buckets" {
  guardrails      = [turbot_guardrail.encryption.id]
  effect          = "MUTE"
  reason          = "Legacy buckets, moving to the new account by April"
  resource_filter = "tags:team=legacy"
  expires         = "2027-03-31"
}
```

**An exemption by a typed filter, with its own notification plan**

```hcl
resource "turbot_typed_filter" "legacy" {
  title  = "Legacy buckets"
  type   = "Resource"
  filter = "tags:team=legacy"
}

resource "turbot_notification_plan" "legacy" {
  kind  = "guardrail"
  title = "Legacy team"
  rules = yamlencode([
    {
      name  = "legacy team"
      kinds = ["episode"]
      email = { to = ["legacy@example.com"] }
    },
  ])
}

resource "turbot_exemption" "legacy_buckets" {
  guardrails           = [turbot_guardrail.encryption.id, turbot_guardrail.versioning.id]
  effect               = "CHECK"
  reason               = "Legacy buckets, reviewed by the platform team"
  title                = "Legacy buckets"
  description          = "Kept in Check until the move"
  resource_filter_id   = turbot_typed_filter.legacy.id
  notification_plan_id = turbot_notification_plan.legacy.id
  tags = {
    owner = "platform"
  }
}
```

## Argument Reference

The following arguments are supported. Every one can change in place: no change replaces the exemption.

- `guardrails` - (Required) A set of guardrail ids, at least one. A change sends the whole set, which replaces the exemption's guardrails. An empty set is an error at plan time: to remove the exemption, destroy it.
- `effect` - (Required) `CHECK`, `MUTE` or `ENFORCE_IF_NEW`, checked at plan time. Guardrails reads these back as `check`, `mute` and `enforce if new`; the provider maps them back, so neither shows as a change.
- `reason` - (Required) Why the exemption exists. It cannot be blank.
- `resource_filter` - (Optional) Filter text, from the exemption allow-list: `resourceId` with `level`, `resourceTypeId` with `resourceTypeLevel`, or `tags:key=value`. Guardrails trims it and checks it at apply.
- `resource_filter_id` - (Optional) The id of a `Resource` [turbot_typed_filter](typed_filter.html). Guardrails copies the filter's text onto the exemption and keeps the two in step, so `resource_filter` reads as left out. Set exactly one of `resource_filter` and `resource_filter_id`: both, or neither, is an error at plan time. Switching from one to the other updates the exemption in place.
- `expires` - (Optional) When the exemption ends: an ISO 8601 date (`2027-03-31`, which Guardrails reads as midnight UTC) or a date and time with its time zone (`2027-03-31T17:00:00Z`, `2027-03-31T12:00:00-05:00`). A time with no zone is an error at plan time. Guardrails stores it in UTC; the provider compares the two as instants, so `2027-03-31` reading back as `2027-03-31T00:00:00.000Z` is not a change. Left out or removed, the exemption has no end date.
- `title` - (Optional) Left out at create, Guardrails uses the reason as the title. Removing it later keeps the title the exemption has.
- `description` - (Optional) Removing it clears it.
- `akas` - (Optional) A list of akas. A change replaces the exemption's akas.
- `tags` - (Optional) A map of tags. Tags are merged: a tag removed from the configuration is removed from the exemption, and tags set outside Terraform show as a change.
- `notification_plan_id` - (Optional) A guardrail notification plan's id, or the built-in guardrail plan's aka, `turbot://notificationPlan/guardrail`. Left out or removed, the exemption uses the default guardrail plan. Needs Guardrails 5.63 or later with the Notifications preview on.

## Attributes Reference

In addition to all the arguments above, the following attributes are exported:

- `id` - Unique identifier of the exemption.

## Import

Exemptions can be imported using the `id`. For example,

```
terraform import turbot_exemption.legacy_buckets 123456789012
```

An exemption deleted outside Terraform is planned for creation again, and destroying one that is already gone succeeds.
