---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_notification_template"
nav:
  title: turbot_notification_template
---

# Data Source: turbot\_notification\_template

This data source reads one notification template: one of the workspace's own, or one Guardrails ships.

It needs Guardrails 5.63 or later with the Notifications preview on, the same as the [turbot_notification_template resource](../r/notification_template.html).

## Example Usage

A shipped template, by its aka, to copy its text into a template of your own:

```hcl
data "turbot_notification_template" "shipped" {
  id = "turbot://notificationTemplate/episode/email"
}

resource "turbot_notification_template" "episode_email" {
  title   = "Episode, in our style"
  kind    = "episode"
  sender  = "email"
  subject = data.turbot_notification_template.shipped.subject
  body    = "${data.turbot_notification_template.shipped.body}<p>Sent by the platform team.</p>"
}
```

A template of the workspace, by its exact title:

```hcl
data "turbot_notification_template" "mine" {
  title  = "Episode, in our style"
  sender = "email"
}
```

## Argument Reference

Set `id`, or `title` with `kind` and `sender` to narrow it. Each finds exactly one template: no match, or more than one, is an error that says how many templates matched.

- `id` - (Optional) The id of the template, or the aka of a shipped one: `turbot://notificationTemplate/<kind>/<sender>`. It cannot be set with `title`, `kind` or `sender`.
- `title` - (Optional) The template's title, matched exactly (leading and trailing spaces aside, and with the case as written).
- `kind` - (Optional) `episode`, `announcement`, `batchedMessages`, `accountSummary` or `adminSummary`. Narrows a search by `title`.
- `sender` - (Optional) `email` or `slack`. Narrows a search by `title`.

## Attributes Reference

- `id` - Unique identifier of the template.
- `title` - The template's title.
- `description` - The template's description.
- `kind` - The template's kind.
- `sender` - The template's sender.
- `subject` - The subject, as Nunjucks text. Empty for Slack, and for a caller who may not read templates.
- `body` - The body, as Nunjucks text. Empty for a caller who may not read templates (Turbot/User or Account/User, or above, on the Turbot root).
- `is_default` - Whether the template is the default for its kind and sender.
- `shipped` - Whether Guardrails ships the template.
- `akas` - The template's akas.
