---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_notification_plan"
nav:
  title: turbot_notification_plan
---

# turbot\_notification\_plan

`Turbot Notification Plan` is a plan of the workspace's own that routes notifications, of one kind. A `guardrail` plan routes the guardrails and exemptions that name it and, while it is the default, every guardrail and exemption that names none. A `workspace` plan routes everything outside a guardrail while it is the default: older controls, stacks and settings.

Notification plans are part of the Notifications preview and need Guardrails 5.63 or later. The preview is on when the feature flag `NOTIFICATIONS_V2` is on in the workspace. On an older server, or with the preview off, `terraform plan` stops with a message that says which.

The two built-in plans, `turbot://notificationPlan/workspace` and `turbot://notificationPlan/guardrail`, are never changed or deleted and are not resources. Read one with the [turbot_notification_plan data source](../d/notification_plan.html).

## Example Usage

```hcl
variable "slack_webhook" {
  type      = string
  sensitive = true
}

resource "turbot_notification_plan" "production" {
  kind        = "guardrail"
  title       = "Production guardrails"
  description = "Email the platform team, and Slack for what is urgent"

  rules = yamlencode([
    {
      name  = "platform team"
      kinds = ["episode"]
      email = { to = ["platform@example.com"] }
    },
    {
      name  = "urgent"
      kinds = ["episode", "announcement"]
      slack = { webhooks = [var.slack_webhook] }
    },
  ])

  reminders = jsonencode([
    { waitAtLeast = "2d", warnBefore = "5d" },
  ])

  is_default = true
}
```

The fields inside `rules` and `reminders` above only show the shape of the arguments: the rule format is Guardrails', and its notification plan documentation lists the fields.

## Argument Reference

The following arguments are supported:

- `kind` - (Required) `workspace` or `guardrail`. A plan's kind is set when it is made: changing it is an error at plan time, and nothing is replaced. Make a new `turbot_notification_plan` instead.
- `title` - (Required) At most 64 characters. The server trims it, so a difference only in leading or trailing spaces is not a change.
- `description` - (Optional) At most 1,024 characters, trimmed. Removing it clears it.
- `rules` - (Required) The plan's rules as one YAML or JSON value (a heredoc, `yamlencode()` or `jsonencode()`), in the Guardrails notification rule format. The provider checks at plan time that the value is a list. Guardrails checks the rest when the plan is applied (the kinds against the plan's kind, the fields, Slack channel names) and names each wrong value. Rules are compared as data, so a change in quoting or layout is not a change. A change to `rules` replaces all the rules.
- `reminders` - (Optional) The plan's reminder schedule as YAML or JSON: a list of `{ waitAtLeast, warnBefore }` bands. `[]` turns reminders off. Left out, Guardrails stores its shipped schedule. Removing the argument puts the shipped schedule back. A plan whose reminders equal the shipped schedule reads as having left the argument out.
- `is_default` - (Optional) `true` makes this plan the default of its kind. Removing the argument, or setting `false`, makes the kind's built-in plan the default again, but only while this plan is still the default. Destroying the default plan makes the built-in plan the default first.

The webhook addresses in `rules` (`slack.webhooks`) are secrets. Pass them in a variable marked `sensitive = true`, as in the example, so Terraform does not show them in a plan. Terraform still writes `rules` to state in clear text, so protect the state file.

As with the provider's other resources, the configuration wins: a plan changed in the console shows as a difference at the next `terraform plan`, and apply puts the configuration back.

## Attributes Reference

In addition to all the arguments above, the following attributes are exported:

- `id` - Unique identifier of the plan.
- `akas` - The plan's akas.

## Import

Notification plans can be imported using the `id`. For example,

```
terraform import turbot_notification_plan.production 123456789012
```

A built-in plan cannot be imported: it is never edited. Read it with the data source and its aka instead.

Destroying a plan that a guardrail or exemption names is refused by Guardrails, in its own words. Remove the name from the guardrail or exemption first.
