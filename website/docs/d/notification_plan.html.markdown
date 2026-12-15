---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_notification_plan"
nav:
  title: turbot_notification_plan
---

# Data Source: turbot\_notification\_plan

This data source reads one notification plan: a plan of the workspace's own, or a built-in one.

It needs Guardrails 5.63 or later with the Notifications preview on, the same as the [turbot_notification_plan resource](../r/notification_plan.html).

## Example Usage

The built-in plan of a kind, by its aka:

```hcl
data "turbot_notification_plan" "builtin" {
  id = "turbot://notificationPlan/guardrail"
}
```

A plan of the workspace, by its exact title:

```hcl
data "turbot_notification_plan" "production" {
  title = "Production guardrails"
}

output "production_rules" {
  value = jsondecode(data.turbot_notification_plan.production.rules)
}
```

## Argument Reference

Set one of these. Each finds exactly one plan: no match, or more than one, is an error that says how many plans matched.

- `id` - (Optional) The id of the plan, or an aka: `turbot://notificationPlan/guardrail` or `turbot://notificationPlan/workspace` for the built-in plans.
- `title` - (Optional) The plan's title, matched exactly (leading and trailing spaces aside, and with the case as written).

## Attributes Reference

- `id` - Unique identifier of the plan.
- `kind` - `workspace` or `guardrail`.
- `title` - The plan's title.
- `description` - The plan's description.
- `is_default` - Whether the plan is the default of its kind.
- `built_in` - Whether the plan is one of the two built-in plans.
- `akas` - The plan's akas.
- `rules` - The plan's rules as JSON. Read them with `jsondecode()`.
- `reminders` - The plan's reminder schedule as JSON.
