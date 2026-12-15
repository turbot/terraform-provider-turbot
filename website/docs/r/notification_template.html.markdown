---
layout: "turbot"
title: "turbot"
template: Documentation
page_title: "Turbot: turbot_notification_template"
nav:
  title: turbot_notification_template
---

# turbot\_notification\_template

`Turbot Notification Template` is one of the workspace's own message templates: one message kind for one sender, with its subject and body, and whether it is the default for that case. Every message is written by the default template for its kind and sender. No guardrail or exemption names a template.

Notification templates are part of the Notifications preview and need Guardrails 5.63 or later. The preview is on when the feature flag `NOTIFICATIONS_V2` is on in the workspace. On an older server, or with the preview off, `terraform plan` stops with a message that says which.

Guardrails ships one template for each of the seven cases: `episode`, `announcement`, `batchedMessages`, `accountSummary` and `adminSummary` by email, and `episode` and `announcement` by Slack. They are read-only and are not resources. Read one with the [turbot_notification_template data source](../d/notification_template.html).

## Example Usage

**An email template**

```hcl
resource "turbot_notification_template" "episode_email" {
  title       = "Episode, in our style"
  description = "The episode email, with our footer"
  kind        = "episode"
  sender      = "email"
  subject     = "Guardrails notification"
  body        = file("${path.module}/episode.html.njk")
  is_default  = true
}
```

**A Slack template**

```hcl
resource "turbot_notification_template" "episode_slack" {
  title  = "Episode on Slack"
  kind   = "episode"
  sender = "slack"
  body   = file("${path.module}/episode.slack.json.njk")
}
```

## Argument Reference

The following arguments are supported:

- `title` - (Required) At most 64 characters, trimmed.
- `description` - (Optional) At most 1,024 characters, trimmed. Removing it clears it.
- `kind` - (Required) `episode`, `announcement`, `batchedMessages`, `accountSummary` or `adminSummary`. Slack takes only `episode` and `announcement`, which is checked at plan time. Changing the kind updates the template in place, as the console's edit does. On the default of its case, Guardrails refuses, and the provider shows that refusal.
- `sender` - (Required) `email` or `slack`. Changing it updates the template in place, the same as `kind`.
- `subject` - (Required for email, refused for Slack) Nunjucks text. Both rules are checked at plan time. A template that becomes a Slack one drops its subject.
- `body` - (Required) The whole message as Nunjucks: the email's HTML, or the Slack message as JSON. Guardrails compiles the subject and body when the template is applied and names the line and column of an error. Use `file()` to keep the text in a file of its own.
- `is_default` - (Optional) `true` makes this template the default for its kind and sender. Guardrails first renders it on every sample of its kind, and refuses it, naming the sample, if one fails. Removing the argument makes the case's shipped template the default again, but only while this template is still the default. Destroying the default template makes the shipped template the default first.

Copying a shipped template is something a person does in the console, so `copiedFrom` is not an argument.

Reading `subject` and `body` needs Turbot/User or Account/User (or above) on the Turbot root. For a caller without it, Guardrails answers null for both, and the provider keeps the values already in state.

## Attributes Reference

In addition to all the arguments above, the following attributes are exported:

- `id` - Unique identifier of the template.

## Import

Notification templates can be imported using the `id`. For example,

```
terraform import turbot_notification_template.episode_email 123456789012
```

A shipped template cannot be imported. Copy its text into a new `turbot_notification_template` instead: read it with the data source and its aka, `turbot://notificationTemplate/<kind>/<sender>`.
