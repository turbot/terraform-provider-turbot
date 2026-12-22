## [1.16.0] - 2026-12-22

### What's new

- `turbot_saml_directory` now has `required_signed_authentication_response`, `required_signed_assertion_response` and `strict_audience_validation`, which turn on the checks Guardrails makes on a sign-in response, and Terraform now notices when one is changed in the console. Leaving them out changes nothing. (#348)

### Bug fixes

- `turbot_profile` can be created and updated on Guardrails 5.61, and a profile and the directory deletes now use Guardrails' own mutations, which need Turbot/Owner where the generic ones asked for Turbot/Admin. A plan that changes a profile's `parent`, `profile_id` or held `external_id`, removes `picture`, or sets `middle_name`, `directory_pool_id` or `last_login_timestamp` to a value Guardrails does not hold is now an error. (#349)

## [1.15.0] - 2026-12-17

### Security

- Bump github.com/aws/aws-sdk-go from 1.19.18 to 1.34.0. (#161)
- Bump golang.org/x/text from 0.3.2 to 0.3.8. (#162)
- Bump golang.org/x/net from 0.0.0-20190502183928-7f726cade0ab to 0.17.0. (#165)
- The fixes from 1.14.3 are in this release too: `client_secret` and `signature_private_key` on the directory resources are marked sensitive, so plans no longer show them, and `turbot_saml_directory` signing works again. (#266)
- Dependencies with known security fixes are updated: go-getter, vault, x/crypto, grpc, xz and oauth2. (#282)
- The provider now parses YAML (the credentials file, a policy setting's `template_input` and `value`) with `gopkg.in/yaml.v2`, which limits a document whose aliases expand far beyond its size (GHSA-6q6q-88xp-6f2r, GHSA-wxc4-f4m6-wwqv). Ordinary documents parse as before, except that a few more plain values such as `1e3` are read as numbers. (#288)

### What's new

- New resources `turbot_guardrail` and `turbot_typed_filter` manage a Guardrails guardrail (its mode, action, settings, grace period and the accounts and resources it applies to) and a saved Account or Resource filter that guardrails can target. Both need Guardrails 5.61 or later and import by id. (#262)
- `turbot_guardrail` has a new optional `resource_types` argument that limits a guardrail to the resource types it names, like "Only these types" in the console. A Guardrails server whose API has no resource types, such as 5.61, refuses it at plan time. (#284)
- New resources and data sources `turbot_notification_plan` and `turbot_notification_template` manage the workspace's notification plans and message templates. They need Guardrails 5.63 or later with the Notifications preview on. (#292)
- New resource `turbot_exemption` manages a guardrail exemption: the guardrails it names, its effect (`CHECK`, `MUTE` or `ENFORCE_IF_NEW`), its reason, the resources it covers and an optional expiry. It needs Guardrails 5.61 or later and imports by id. (#297)
- `turbot_guardrail` has new optional `severity` and `notification_plan_id` arguments, so a guardrail can set its own severity and choose the notification plan that routes its messages. They need Guardrails 5.63 or later, and `notification_plan_id` also needs the Notifications preview on. (#300)
- `filter` on `turbot_policy_pack` is deprecated: setting it now shows a warning, and nothing else changes. Use `turbot_policy_pack_attachment` to attach a pack. (#331)

### Bug fixes

- `turbot_policy_setting` now checks `precedence` at plan time: it must be `REQUIRED` or `RECOMMENDED`, where a lowercase value or `must` used to fail at apply after other resources were made. The docs say `precedence` defaults to `REQUIRED`, and the examples use valid values. (#275)
- A `turbot_grant` or `turbot_grant_activation` deleted outside Terraform is now dropped from state on refresh, so the next plan creates it again. Before, the refresh failed with `resource not found` until the resource was removed from state by hand. (#291)
- A `turbot_control_mute` whose control was removed, or that no longer has a mute, outside Terraform is now dropped from state on refresh instead of failing or crashing the provider. An import now reads the control by the id given to `terraform import`. (#298)
- `turbot_saml_directory` no longer sends the deprecated `pool_id`, which Guardrails rejects, so a directory that sets it can be created and updated again. A refresh or import of a `turbot_control_mute` now reads its control with a query Guardrails accepts. (#302)
- Several `turbot_control_mute` resources in one run now each keep their own note, end date and control, where before a later mute could be sent with no end date or fail with `concurrent map writes`. Changing a mute's control, resource or control type now replaces it, so the old control is unmuted. (#328)
- A create whose follow-up read fails, for instance in a brief outage, now keeps the new object in state, so the next apply no longer makes a second one or replaces it. A `turbot_policy_setting` whose update fails now stays in state with its old value. (#329)
- `user_search_attributes` on `turbot_ldap_directory` now works: it is read, updated and imported as a list, where creating, refreshing or importing a directory with it used to fail. Removing it clears the list in Guardrails. (#330)
- Directory resources now send `false` Booleans and tag changes to Guardrails on update, where before turning an option off or changing a tag reported success and changed nothing. An argument Guardrails cannot update, such as `profile_id_template` or `parent`, is now an error at plan time that names it. (#332)
  - Update needs: A plan that changes `profile_id_template`, `group_profile_id_template`, `server` or `parent` on a directory, smart folder or policy pack now fails at plan time: change the value back, or delete the resource and create it again.
- `turbot_policy_value` now returns a list or an object in `value` as JSON, so `jsondecode` reads it back, and a whole number with all its digits. A policy with no value gives an empty string instead of `<nil>`. (#333)
  - Update needs: A configuration that reads a list or an object from `turbot_policy_value`'s `value` as text must now use `jsondecode`.
- An update of `turbot_resource` or `turbot_file` no longer fails with `unexpected end of JSON input` for an imported resource or a file without content. Removing `metadata` or `full_metadata` from the configuration now removes its keys in Guardrails. (#335)
- `turbot_shadow_resource` now waits, up to the `create` timeout, for a `filter` that matches nothing yet, where before it crashed the provider. When nothing matches in time, the apply fails and names the filter. (#336)
- The provider block's `workspace` is now always used, where before it was ignored unless the block also set both keys, so an apply could change another workspace. Each value is now looked up on its own: the block first, then the profile it names, then the environment, then `TURBOT_PROFILE` or the default profile. (#338)
  - Update needs: Check which workspace and keys each setup now uses if its provider block sets `workspace` without keys, or both keys without `workspace`: these now connect differently. A block that sets only one of `access_key` and `secret_key` is now an error.
- A refresh now reads back `issuer` on `turbot_saml_directory`, `tags` and `akas` on `turbot_file`, and `akas` on `turbot_resource`, so a change made outside Terraform shows in the next plan. An aka that Guardrails adds itself, such as an ARN, is not a change. (#339)
- Removing a tag, or an argument such as `group_filter`, `filter` or `akas`, now clears it in Guardrails, where before it stayed and every plan showed the change again. Removing an argument Guardrails cannot clear is now an error at plan time that names it. (#340)
  - Update needs: A plan that removes an argument Guardrails cannot clear, such as a directory's `description`, now fails at plan time: set a new value instead of removing it.

## 1.14.3 (November 11, 2026)

BREAKING CHANGES:

* `resource/turbot_google_directory`, `resource/turbot_saml_directory`: A root module `output` that refers to `client_secret` or `signature_private_key` must now set `sensitive = true`. Without it, Terraform 0.15 and later and OpenTofu stop with `Output refers to sensitive values`. Outputs in child modules are not affected.

SECURITY:

* `resource/turbot_google_directory`, `resource/turbot_saml_directory`: `client_secret` and `signature_private_key` are now marked sensitive, so `terraform plan` and `terraform apply` show `(sensitive value)` instead of the secret. Before, a secret set from a literal or from a variable without `sensitive = true` appeared in plan output, CI logs and saved plans. A value from a `sensitive = true` variable was already hidden. Upgrading causes no plan changes and no API calls. Terraform still writes both values to state in clear text, so protect the state file. The JSON plan (`terraform show -json`) also still holds the values; it now marks them in `after_sensitive`. Reported by [kta1kri](https://github.com/kta1kri). ([GHSA-7jmh-m2pr-47hj](https://github.com/turbot/terraform-provider-turbot/security/advisories/GHSA-7jmh-m2pr-47hj))
* `provider`: `secret_key` is now marked sensitive. Terraform does not show provider arguments in plan output, so nothing visible changes. A unit test now fails the build if any attribute whose name contains `secret`, `password`, `private_key` or `token` is not marked sensitive.

BUG FIXES:

* `resource/turbot_saml_directory`: Request signing now works, and a directory saved in the Guardrails console can be read again. Every read, create and update failed with `cannot unmarshal bool into Go struct field SamlDirectory.Data.Resource.SignRequests of type string` once `signRequests` was set, and the console sets it on every save, so a directory that anyone saved in the console could no longer be refreshed or imported. A `signature_private_key` failed in the same way, because Guardrails returns a reference to the stored secret, not the key: the create made the directory in Guardrails and then failed, leaving it out of state. `sign_requests` sent its string to an input that takes a Boolean, so Guardrails refused every create that set it.
* `resource/turbot_saml_directory`: `sign_requests` takes `true` or `false` and is sent to Guardrails as a Boolean. It stays a string attribute, so existing state needs no change, and `sign_requests = true` also works. `Enabled` and `Disabled`, which the documentation listed, never worked and are now refused at plan time.
* `resource/turbot_saml_directory`: `signature_private_key` is no longer read back. State keeps the configured key, as for `client_secret` in `turbot_google_directory`.
* `resource/turbot_saml_directory`: `signature_algorithm` takes `SHA1`, `SHA256` or `SHA512`. Guardrails stores `SHA-256`, which showed as a change on every plan; the stored form is now read as `SHA256`.
* `resource/turbot_saml_directory`: `sign_requests` and `signature_algorithm` are now computed when not set, so a value saved in the console does not show as a change for a configuration that leaves them out.

## 1.14.2 (October 21, 2026)

BREAKING CHANGES:

* The provider now requires macOS 12 Monterey or later on macOS. Go 1.23 dropped support for macOS 10.15 Catalina and Go 1.25 dropped macOS 11 Big Sur.

SECURITY:

* Rebuilt with Go 1.26.10, which refuses TLS certificate chains through the eight compromised eMudhra intermediate CAs ([golang/go#82345](https://go.dev/issue/82345)). 1.14.1 was built with Go 1.22.12, so wherever the operating system's CA store still trusts the eMudhra root, anyone on the network path holding one of the leaked keys could impersonate the Guardrails API and capture the provider's access keys.

## 1.14.1 (August 25, 2026)

BUG FIXES:

* `resource/turbot_policy_setting`: Reading a policy setting no longer requires Turbot/Admin on the setting's target resource when the policy type holds no secret. The read requested `secretValue`/`secretValueSource` unconditionally, and Guardrails guards those two fields with their own check — Turbot/Admin at the resource the setting is made on, Turbot/Owner at the Turbot root for SECRET-level types — regardless of whether the policy type holds a secret, so any identity below Admin failed every refresh with `Forbidden: Insufficient permissions for resource <id>`. On that Forbidden the provider now retries without the secret fields, which for non-secret policy types return the same data at Turbot/Metadata level. Identities that could read before take exactly the old single-query path. ([#254](https://github.com/turbot/terraform-provider-turbot/issues/254))
* `resource/turbot_policy_setting`: A setting whose policy type genuinely is secret is now refused with an error naming the grant required to read it, instead of a bare `Forbidden` — and never has the secret placeholder written into Terraform state. Writes are unaffected: Guardrails enforces Turbot/Admin on create, update and delete server-side as before, and refuses a create against a resource and policy type that already have a setting. ([#254](https://github.com/turbot/terraform-provider-turbot/issues/254))

## 1.14.0 (August 18, 2026)

ENHANCEMENTS:

* `provider`: New `request_timeout` argument bounds each Guardrails API request (a Go duration string such as `"30s"` or `"10m"`, default `15m`). Previously `doRequest` used `context.Background()` with no deadline, so a hung connection hung the whole apply indefinitely — and after the per-target attachment serialisation added in #246, a hung call also held that target's lock and stalled every sibling write to the same resource. The default is deliberately generous, since Guardrails harvest and control operations can be legitimately slow; raise it for resources whose operations run long. ([#250](https://github.com/turbot/terraform-provider-turbot/issues/250))

BUG FIXES:

* `errors`: `NotFoundError` no longer matches the substring `not found` anywhere in an error. It matched `(?i)not found` against the whole message, so an unrelated error that merely mentioned a missing dependency (for example `"policy type not found"`, which the provider itself generates in the policy setting resource) could be read as "the resource is gone" and drop a live resource from Terraform state. It now matches only the not-found shapes observed live against a workspace — the structured `Not Found:` prefix and the provider's own `resource not found:` wrapping. This is a strictly narrower match, so it cannot introduce new false positives (it never newly classifies an unrelated error as not-found); an unrecognised shape degrades to a loud refresh error rather than a silent state drop, and is logged under `TF_LOG=DEBUG` so it is discoverable. ([#250](https://github.com/turbot/terraform-provider-turbot/issues/250))

SECURITY:

* Hardened GraphQL query construction: every query builder that interpolated a caller-supplied value into the query document now passes it as a GraphQL variable instead, matching what the mutations in this client already do. This covers the twelve read/delete builders that took an identifier plus the five that took a config-reachable `uri`/`resourceId`, `filter`, or `orgName`/`modName` (`readPolicyValueQuery`, `readResourceListQuery`, `modVersionsQuery`, `findPolicySettingQuery`, `findPolicyTypeQuery`), closing the class rather than a subset of it. A source scan over `queries.go` now fails the build if any future builder reintroduces the pattern. Each argument's GraphQL type was confirmed by schema introspection before conversion. ([#250](https://github.com/turbot/terraform-provider-turbot/issues/250))

## 1.13.4 (August 17, 2026)

BUG FIXES:

* `resource/turbot_policy_pack_attachment`: Fixed `Forbidden: Insufficient permissions` for identities holding permissions only on the attachment target. Policy packs live at the Turbot root by default, and the provider resolved them through the generic `resource(id:)` query, which Guardrails authorizes against the pack wherever it sits. The pack is now resolved through `policyPack(id:)` — the query the Guardrails console uses — and `Exists` checks the attachment from the resource side via `attachedSmartFolders` instead of reading the pack. Both numeric IDs and AKAs continue to work for `policy_pack` and `resource`. ([#244](https://github.com/turbot/terraform-provider-turbot/issues/244))
* `resource/turbot_smart_folder_attachment`: Same fix applied. ([#244](https://github.com/turbot/terraform-provider-turbot/issues/244))
* `resource/turbot_policy_pack_attachment`: Fixed attachments being silently dropped when several policy packs are attached to the same resource in one apply. `attachSmartFolders` is read-modify-write on the target's attachment list, so concurrent calls for one target lost updates — attaching six packs to one folder reported success for all six and persisted four, with no error, leaving the difference to surface as drift on a later plan. Attachment writes are now serialised per target resource, and a write that does not persist fails loudly instead of being reported as successful. Detaches are verified too: a lost detach previously had no backstop at all, leaving a pack attached and still evaluating after Terraform had dropped it from state. ([#246](https://github.com/turbot/terraform-provider-turbot/issues/246))
* `resource/turbot_smart_folder_attachment`: Same fix applied. ([#246](https://github.com/turbot/terraform-provider-turbot/issues/246))
* `resource/turbot_policy_pack_attachment`, `resource/turbot_smart_folder_attachment`: `Exists` no longer decides whether an attachment has left the workspace by matching `not found` in error text. `errors.NotFoundError` matches that phrase anywhere, so an unrelated not-found could drop a live attachment out of state and have Terraform recreate it. The attachment read now asks the API to return null for a missing target (`notFound: RETURN_NULL`) and the decision is made from the response shape. ([#246](https://github.com/turbot/terraform-provider-turbot/issues/246))

SECURITY:

* The policy pack read queries introduced above pass their identifier as a GraphQL variable rather than interpolating it into the query document, matching what every mutation in this client already does. Interpolation would allow a config-supplied identifier containing a double quote to escape the string literal and append arbitrary GraphQL, executed with the provider's credentials. ([#244](https://github.com/turbot/terraform-provider-turbot/issues/244))
* CI no longer injects live Guardrails workspace credentials into the unit-test matrix, which never used them — acceptance tests self-skip without `TF_ACC=1`. ([#244](https://github.com/turbot/terraform-provider-turbot/issues/244))

## 1.13.3 (May 4, 2026)

BUG FIXES:

* `resource/turbot_policy_pack_attachment`: Fixed an error where passing an AKA string (e.g. `enforce_gcp_storage_bucket_policy_trusted_access`) for `policy_pack` caused `"smart folder ids not eligible for attachment"`. The AKA is now resolved to a numeric Turbot ID before calling the mutation. Also suppresses spurious plan diffs when the config uses an AKA but state holds the resolved numeric ID. ([#241](https://github.com/turbot/terraform-provider-turbot/pull/241))
* `resource/turbot_smart_folder_attachment`: Same fix applied — AKA strings in `smart_folder` are now resolved to numeric IDs before attachment. ([#241](https://github.com/turbot/terraform-provider-turbot/pull/241))

## 1.13.2 (February 12, 2026)

DOCUMENTATION:

* `resource/turbot_profile`: Fixed markdown formatting for the heading so it displays correctly in the Terraform registry documentation. ([#232](https://github.com/turbot/terraform-provider-turbot/issues/232))

## 1.13.1 (January 29, 2026)

BUG FIXES:

* Fixed a GraphQL syntax error when querying the `turbot_control` data source using control type and resource. ([#233](https://github.com/turbot/terraform-provider-turbot/issues/233))

## 1.13.0 (August 14, 2025)

ENHANCEMENTS:

* Added support for `tags` to the `turbot_policy_pack` resource. ([#228](https://github.com/turbot/terraform-provider-turbot/issues/228))

Note: This fix requires Turbot Enterprise (TE) version 5.52.3 or later.

## 1.12.5 (August 6, 2025)

BUG FIXES:

* Fixed an issue in the `turbot_file` resource where removed keys in the content field were incorrectly sent as `"key": null` in the update payload. The provider now sends the content exactly as specified in the Terraform configuration, ensuring that only the intended keys appear in the Turbot console. ([#224](https://github.com/turbot/terraform-provider-turbot/issues/224))

## 1.12.4 (July 23, 2025)

BUG FIXES:

* Resolved a bug where destroying a policy pack via Terraform did not delete the policy pack if it was still attached to resources. The `terraform destroy` command now provides a clear and meaningful error message when such attachments exist. ([#220](https://github.com/turbot/terraform-provider-turbot/issues/220))

Note: This fix requires Turbot Enterprise (TE) version 5.52.1 or later.

## 1.12.3 (June 25, 2025)

BUG FIXES:

* There was an issue in the policySetting resource where the log message was not correctly formed when attempting to create policy settings for non-existent or uninstalled policy types. The log message is now more informative and precise. ([#214](https://github.com/turbot/terraform-provider-turbot/issues/214))

* SAML certificate updates via Terraform applied successfully but didn't persist in the backend. These updates are now processed correctly. ([#216](https://github.com/turbot/terraform-provider-turbot/issues/216))

## 1.12.2 (May 12, 2025)

ENHANCEMENTS:

* Improved sensitive data masking in log outputs to include additional value types. ([#210](https://github.com/turbot/terraform-provider-turbot/issues/210))

## 1.12.1 (May 08, 2025)

BUG FIXES:

* Resolved an issue where parent updates in `resource_turbot_file` were silently ignored. These updates are now processed correctly to ensure changes are properly applied. ([#206](https://github.com/turbot/terraform-provider-turbot/issues/206))


## 1.12.0 (February 19, 2025)

FEATURES:

* **New Resource:** `turbot_control_mute` ([#189](https://github.com/turbot/terraform-provider-turbot/issues/189))

BUG FIXES:

* Fixed typo in error message. ([#184](https://github.com/turbot/terraform-provider-turbot/issues/184))

DOCUMENTATION:

* `resource/turbot_policy_pack`: Update example for `turbot_policy_pack` resource. ([#188](https://github.com/turbot/terraform-provider-turbot/issues/188))
* Fixed spacing in `turbot_turbot_directory` documentation. ([#192](https://github.com/turbot/terraform-provider-turbot/issues/192))

## 1.11.2 (September 20, 2024)

BUG FIXES:

* `resource/turbot_policy_pack_attachment`: terraform apply failed to detect existing Policy Pack attachments. ([#181](https://github.com/turbot/terraform-provider-turbot/issues/181))

## 1.11.1 (July 15, 2024)

DOCUMENTATION:

* `resource/turbot_policy_pack`: Added documentation for `akas` attribute for the resource. ([#179](https://github.com/turbot/terraform-provider-turbot/issues/179))

## 1.11.0  (July 12, 2024)

FEATURES:

* **New Resource:** `turbot_policy_pack` ([#171](https://github.com/turbot/terraform-provider-turbot/issues/171))
* **New Resource:** `turbot_policy_pack_attachment` ([#173](https://github.com/turbot/terraform-provider-turbot/issues/173))

ENHANCEMENTS:

* `resource/turbot_smart_folder`: The `parent` argument is now optional and defaults to `tmod:@turbot/turbot#/`. ([#177](https://github.com/turbot/terraform-provider-turbot/issues/177))

## 1.10.1 (Febuary 05, 2024)

BUG FIXES:

* `resource/turbot_file`: terraform apply failed to update `content` of an existing File.([#166](https://github.com/turbot/terraform-provider-turbot/issues/166))

## 1.10.0 (July 27, 2023)

DOCUMENTATION:

* Rebrand to Turbot Guardrails provider. ([#159](https://github.com/turbot/terraform-provider-turbot/issues/159)). Resource and data source names in this provider have not changed to maintain compatibility, your existing templates will continue to work as without need to change anything.

## 1.9.1 (July 11, 2022)

DOCUMENTATION:

* `resource/resource_turbot_google_directory`, `resource/resource_turbot_smart_folder`, `resource/resource_turbot_smart_folder_attachment` and `resource/resource_turbot_watch`: Documentation format updated. ([#154](https://github.com/turbot/terraform-provider-turbot/issues/154))

## 1.9.0 (July 11, 2022)

FEATURES:

* **New Resource:** `turbot_watch` ([#129](https://github.com/turbot/terraform-provider-turbot/issues/129))

## 1.8.3 (February 10, 2022)

ENHANCEMENTS:

* Provider is now supported on `darwin/arm64` and `windows/arm64` platforms. ([#149](https://github.com/turbot/terraform-provider-turbot/issues/149))

## 1.8.2 (March 23, 2021)

BUG FIXES:

* `resources/turbot_policy_setting`: Terraform import should save the resource information in the state file. ([#143](https://github.com/turbot/terraform-provider-turbot/issues/143))

## 1.8.1 (February 19, 2021)

BUG FIXES:

* Improve error handling upon failure to parse the credentials file. ([#141](https://github.com/turbot/terraform-provider-turbot/issues/141))

## 1.8.0 (February 4, 2021)

ENHANCEMENTS:

* `resource/resource_turbot_folder`: Add akas argument to make consistent with turbot_file. ([#91](https://github.com/turbot/terraform-provider-turbot/issues/91))
* Improve clarity of error messages. ([#134](https://github.com/turbot/terraform-provider-turbot/issues/134))

BUG FIXES:

* `resource/resource_turbot_folder`: After removing description attribute, plan constantly shows a diff. ([#127](https://github.com/turbot/terraform-provider-turbot/issues/127))

DOCUMENTATION:

* `resource/resource_turbot_resource` and `resource/resource_turbot_ldap_directory`: Documentation updated ([#132](https://github.com/turbot/terraform-provider-turbot/issues/132))

## 1.7.0 (October 5, 2020)

FEATURES:

* **New Resource:** `turbot_ldap_directory` ([#56](https://github.com/turbot/terraform-provider-turbot/issues/56))

ENHANCEMENTS:

* `resource/resource_turbot_resource`: Introduced arguments `full_data` and `full_metadata` to provide alternatives to `data` and `metadata`. These allow you to fully manage the resource data/metadata(any additional properties not in the config are deleted). Refer to resource documentation for full details.

BUG FIXES:

* `resource/resource_turbot_file`: When creating a resource with no `content` attribute set, `apply` operation fails. ([#117](https://github.com/turbot/terraform-provider-turbot/issues/117))
* `resource/resource_turbot_folder`: After deletion of `description` attribute, `plan` operation shows a diff. ([#127](https://github.com/turbot/terraform-provider-turbot/issues/127))
* The profile argument in provider config had lower precedence than TURBOT_PROFILE set in environment variables. This has been corrected to give the provider config higher precedence.

## 1.6.3 (August 24, 2020)

BUG FIXES:

* `resource/resource_turbot_mod`: After successful import, an additional mod install operation is triggered when running terraform apply. ([#95](https://github.com/turbot/terraform-provider-turbot/issues/75))
* Certain errors caused the error handling code to crash. ([#108](https://github.com/turbot/terraform-provider-turbot/issues/108))

## 1.6.2 (August 17, 2020)

BUG FIXES:

* `resource/resource_turbot_google_directory`: After creation of resource, `terraform plan` shows a change required for the attribute `hosted_name`. ([#75](https://github.com/turbot/terraform-provider-turbot/issues/75))
* `resource/resource_turbot_profile`: After creation of resource, `terraform plan` shows a change required for the attribute `picture`. ([#78](https://github.com/turbot/terraform-provider-turbot/issues/78))

## 1.6.1 (July 28, 2020)

Transfer provider to Hashicorp registry. No user-facing changes.

## 1.6.0 (July 20, 2020)

FEATURES:

* **New Data Source:** `turbot_control` ([#32](https://github.com/turbot/terraform-provider-turbot/issues/32))

ENHANCEMENTS:

* `resource/resource_turbot_saml_directory`:  Add argument `allow_idp_initiated_sso`to provide support for Allow IdP-initiated SSO. ([#39](https://github.com/turbot/terraform-provider-turbot/issues/39))
* `resource/resource_turbot_mod`: Add `timeout` block to support `create` timeout. This is the length of time  provider waits for mod installation to complete. Default value is 15min ([#53](https://github.com/turbot/terraform-provider-turbot/issues/53))

## 1.5.0 (July 15, 2020)

ENHANCEMENTS:

* Internal errors (5xx) received from the Turbot server will now show a friendly error message. We hope you never see them, but if you do, they should be easier to understand. ([#54](https://github.com/turbot/terraform-provider-turbot/issues/54))

## 1.4.0 (July 09, 2020)

FEATURES:

* **New Resource:** `turbot_file` ([#34](https://github.com/turbot/terraform-provider-turbot/issues/34))

BUG FIXES:

* `resource/resource_turbot_saml_directory`: Deprecate `group_id_template` and `pool_id` arguments, as these are no longer required or supported by the Turbot API. If passed, these parameters will be ignored. ([#37](https://github.com/turbot/terraform-provider-turbot/issues/37))
* `resource/resource_turbot_local_directory`: Deprecate `group_id_template`, `login_name_template` and `pool_id` arguments, as these are no longer required or supported by the Turbot API. If passed, these parameters will be ignored. ([#37](https://github.com/turbot/terraform-provider-turbot/issues/37))

## 1.3.1 (July 02, 2020)

BUG FIXES

* `resource/resource_turbot_mod`: After creation of resource, when running `terraform plan`, `version_current` attribute gives a `diff` .([#38](https://github.com/turbot/terraform-provider-turbot/issues/38))

## 1.3.0 (May 29, 2020)

ENHANCEMENTS:

* `resource/resource_turbot_policy_setting`: `template_input` attribute now supports either a string or an array of strings in `YAML` format. ([#11](https://github.com/turbot/terraform-provider-turbot/issues/11))
* `resource/resource_turbot_shadow_resource`: Add `timeout` block to support `create` timeout. Default value of `create` timeout is 5min ([#19](https://github.com/turbot/terraform-provider-turbot/issues/19))

BUG FIXES

* `resource/resource_turbot_smart_folder_attachment`: After importing a resource, when running `terraform plan`, a resource replacement would be required.([#8](https://github.com/turbot/terraform-provider-turbot/issues/8))

## 1.2.0 (May 20, 2020)

FEATURES:

* **New Resource:** `turbot_turbot_directory` ([#1](https://github.com/turbot/terraform-provider-turbot/issues/1))

ENHANCEMENTS:

* `resource/resource_turbot_saml_directory`:  Add arguments `allow_group_syncing`,`profile_groups_attribute`, `group_filter` and default value of `name_id_format` to `UNSPECIFIED`. ([#3](https://github.com/turbot/terraform-provider-turbot/issues/3))

BUG FIXES

* `resource/resource_turbot_resource`: Fix `Data validation error` while doing a update on resource.([#13](https://github.com/turbot/terraform-provider-turbot/issues/13))

## 1.1.0 (April 21, 2020)

BUG FIXES

* `resource/resource_turbot_google_directory`: For security, the client secret is not read from the resource. This causes diffs to be identified after importing the resource, requiring replacement of the resource. Suppress diffs caused by client_secret.([#66](https://github.com/turbot/terraform-provider-turbot/issues/66))

## 1.0.4 (February 26, 2020)

BUG FIXES

* `resource/resource_turbot_resource`: Import was not setting the type property, causing terraform plan to require replacement of the resource.([#62](https://github.com/turbot/terraform-provider-turbot/issues/62))

## 1.0.3 (February 25, 2020)

BUG FIXES

* `resource/resource_turbot_policy_setting`: Import was not setting the type property, causing terraform plan to require replacement of the resource.([#57](https://github.com/turbot/terraform-provider-turbot/issues/57))

TECHNICAL:

* `resource/resource_turbot_google_directory`:  Invalid properties were being passed to the turbot API.([#56](https://github.com/turbot/terraform-provider-turbot/issues/56))

## 1.0.2 (February 11, 2020)

BUG FIXES

* `resource/resource_turbot_resource`: Import was failing with error: `Unexpected JSON`.([#50](https://github.com/turbot/terraform-provider-turbot/issues/50))

## 1.0.1 (February 5, 2020)

ENHANCEMENTS:

* `resource/resource_turbot_shadow_resource`: Improved error handling with retries to improve resilience.([#42](https://github.com/turbot/terraform-provider-turbot/issues/42))

## 1.0.0 (December 18, 2019)

GENERAL

* Add MPL license

## 1.0.0-beta.13 (December 12, 2019)

BUG FIXES

* `resource/resource_turbot_smart_folder`: Smart folder creation was failing due to invalid graphql mutation.([#183](https://github.com/turbotio/terraform-provider-turbot/issues/183))

TECHNICAL:

* Update acceptance test function names to have underscores.([#186](https://github.com/turbotio/terraform-provider-turbot/issues/186))

ENHANCEMENTS:

* Improved error logging. ([#182](https://github.com/turbotio/terraform-provider-turbot/issues/182))

## 1.0.0-beta.12 (December 12, 2019)

BUG FIXES

* `resource/turbot_shadow_resource`: When an aka is provided in the `resource` argument, multiple results are sometimes being returned. Use a `resource` query instead of a `resourceList` query with the filter `resource:<aka>`.([#176](https://github.com/turbotio/terraform-provider-turbot/issues/176))

ENHANCEMENTS:

* Add documentation for resources and data sources ([#178](https://github.com/turbotio/terraform-provider-turbot/issues/178))
* Add vendor folder to git ([#181](https://github.com/turbotio/terraform-provider-turbot/issues/181))

## 1.0.0-beta.11 (December 6, 2019)

BUG FIXES

* `resource/turbot_shadow_resource`: `read error`. When doing the read of tracked resource, the shadow resource read query returns `child elements` as well. Fix this return tracked resource.([#162](https://github.com/turbotio/terraform-provider-turbot/issues/162))

TECHNICAL:

* Fix `buildProperties` function to support `implicit & explicit` mapping ([#164](https://github.com/turbotio/terraform-provider-turbot/issues/164))
* `resource/turbot_folder` : update `create/update` mutations to accomodate `read` operation attribute changes([#154](https://github.com/turbotio/terraform-provider-turbot/issues/154))
* `resource/turbot_local_directory` : update `create/update` mutations to accomodate `read` operation attribute changes([#156](https://github.com/turbotio/terraform-provider-turbot/issues/156))
* `resource/turbot_local_directory_user` : update `create/update` mutations to accomodate `read` operation attribute changes([#160](https://github.com/turbotio/terraform-provider-turbot/issues/160))
* `resource/turbot_saml_directory` : update `create/update` mutations to accomodate `read` operation attribute changes([#166](https://github.com/turbotio/terraform-provider-turbot/issues/166))
* `resource/turbot_mod` : update `create/update` mutations to accomodate `read` operation attribute changes([#170](https://github.com/turbotio/terraform-provider-turbot/issues/170))
* `resource/turbot_grant_activation` : update `create/update` mutations to accomodate `read` operation attribute changes([#168](https://github.com/turbotio/terraform-provider-turbot/issues/168))
* `resource/turbot_policy_setting` : update `create/update` mutations to accomodate `read` operation attribute changes([#168](https://github.com/turbotio/terraform-provider-turbot/issues/168))
* `resource/turbot_google_directory` : update `create/update` mutations to accomodate `read` operation attribute changes([#168](https://github.com/turbotio/terraform-provider-turbot/issues/168))
* `resource/turbot_smart_folder` : update `create/update` mutations to accomodate `read` operation attribute changes([#168](https://github.com/turbotio/terraform-provider-turbot/issues/168))
* `resource/turbot_profile` : update `create/update` mutations to accomodate `read` operation attribute changes([#158](https://github.com/turbotio/terraform-provider-turbot/issues/154))

## 1.0.0-beta.10 (November 20, 2019)

BUG FIXES

* Update Error handling for `not found` and `data validation` errors to correctly match error strings([#143](https://github.com/turbotio/terraform-provider-turbot/issues/143))

## 1.0.0-beta.9 (November 11, 2019)

BUG FIXES

* `resource/turbot_shadow_resource` : `deletion error`. When the tracked resource is deleted, the shadow resource would display an error. Fix this to delete the shadow resource when the tracked resource is deleted.([#127](https://github.com/turbotio/terraform-provider-turbot/issues/127))

ENHANCEMENTS:

* `resource/turbot_profile` : make `directory_pool_id` optional
* `resource/turbot_folder` : make `description` optional

## 1.0.0-beta.8 (November 4, 2019)

NOTES:
This requires core version >=5.0.0-beta.96

ENHANCEMENTS:

* `resource/turbot_policy_setting` : change default precedence to `REQUIRED`. ([#125](https://github.com/turbotio/terraform-provider-turbot/issues/125))
* `resource/turbot_policy_setting` : add `resource_akas` property and diff suppression. ([#116](https://github.com/turbotio/terraform-provider-turbot/issues/116))

BUG FIXES

* `data-source/turbot_policy_value` : handle resource not found error. ([#124](https://github.com/turbotio/terraform-provider-turbot/issues/124))

## 1.0.0-beta.7 (October 22, 2019)

BREAKING CHANGES

* `resource/turbot_grant` : change `profile` property to `identity` ([#106](https://github.com/turbotio/terraform-provider-turbot/issues/106))

TECHNICAL:

* `resource/turbot_grant` : to use new mutations ([#109](https://github.com/turbotio/terraform-provider-turbot/issues/109))
* `resource/turbot_grant_activation` : to use new mutations ([#110](https://github.com/turbotio/terraform-provider-turbot/issues/110))
* `resource/turbot_mod` : to use new mutations ([#111](https://github.com/turbotio/terraform-provider-turbot/issues/111))
* `resource/turbot_policy_setting` : to use new mutations ([#112](https://github.com/turbotio/terraform-provider-turbot/issues/112))
* `resource/turbot_smart_folder` : to use new mutations ([#104](https://github.com/turbotio/terraform-provider-turbot/issues/104))
* `resource/turbot_smart_folder_attachment` : to use new mutations ([#104](https://github.com/turbotio/terraform-provider-turbot/issues/104))

## 1.0.0-beta.6 (October 14, 2019)

ENHANCEMENTS:

* Add support for credentials profiles. ([#57](https://github.com/turbotio/terraform-provider-turbot/issues/57))
* `resource/turbot_grant` : change arguments `permission_type` and `permission_level` to `type` and `level`. ([#92](https://github.com/turbotio/terraform-provider-turbot/issues/92))
* `resource/turbot_policy_setting` : rename `policy_type` to `type`. ([#87](https://github.com/turbotio/terraform-provider-turbot/issues/87))
* `resource/turbot_policy_value` : rename `policy_type` to `type`. ([#86](https://github.com/turbotio/terraform-provider-turbot/issues/86))
* `resource/turbot_resource` : data provider schema. ([#42](https://github.com/turbotio/terraform-provider-turbot/issues/42))
* `resource/turbot_mod` : default `parent` property to the turbot resource. ([#93](https://github.com/turbotio/terraform-provider-turbot/issues/93))
* Update client to support renamed credentials environment variables `TURBOT_ACCESS_KEY` and `TURBOT_SECRET_KEY` ([#90](https://github.com/turbotio/terraform-provider-turbot/issues/90))

TECHNICAL

* Move MapFromResourceData and StoreAkas to helpers. ([#89](https://github.com/turbotio/terraform-provider-turbot/issues/89))
* Update all resources to support new resource mutation schema.  ([#94](https://github.com/turbotio/terraform-provider-turbot/issues/94))
* Create helpers package. ([#89](https://github.com/turbotio/terraform-provider-turbot/issues/89))

BUG FIXES

* Update client.BuildApiUrl to require both workspace and installation domain to be provided (e.g. `bananaman-turbot.putney.turbot.io`, rather than just `bananaman-turbot.putney`) ([#98](https://github.com/turbotio/terraform-provider-turbot/issues/98))

## 1.0.0-beta.5 (October 03, 2019)

BUG FIXES:

* `resource/turbot_mod` : failing to install mods. Add error handling to the code to check for existing mod. ([#82](https://github.com/turbotio/terraform-provider-turbot/issues/82))

FEATURES:

* **New Resource:** `turbot_grant_activation` ([#79](https://github.com/turbotio/terraform-provider-turbot/issues/79))

ENHANCEMENTS:

* Add support for terraform 0.12. ([#75](https://github.com/turbotio/terraform-provider-turbot/issues/75))
* Update all directory resource schemas to make status and directory_type computed.([#76](https://github.com/turbotio/terraform-provider-turbot/issues/76))
* `resource/turbot_policy_setting` : support encryption of value and value_source in state file. ([#77](https://github.com/turbotio/terraform-provider-turbot/issues/77))
* `resource/turbot_google_directory` : support encryption of client_secret in state file. ([#47](https://github.com/turbotio/terraform-provider-turbot/issues/47))

## 1.0.0-beta.4 (September 30, 2019)

FEATURES:

* **New Resource:** `turbot_grant` ([#31](https://github.com/turbotio/terraform-provider-turbot/issues/31))
* **New Resource:** `turbot_smart_folder` ([#39](https://github.com/turbotio/terraform-provider-turbot/issues/39))
* **New Resource:** `turbot_smart_folder_attachment` ([#39](https://github.com/turbotio/terraform-provider-turbot/issues/39))
* **New Resource:** `turbot_shadow_resource` ([#62](https://github.com/turbotio/terraform-provider-turbot/issues/62))

ENHANCEMENTS:

* Add tags support to various resources  ([#55](https://github.com/turbotio/terraform-provider-turbot/issues/55)):
  * `turbot_folder`
  * `turbot_resource`
  * `turbot_local_directory`
  * `turbot_saml_directory`
  * `turbot_google_directory`

## 1.0.0-beta.3 (September 20, 2019)

FEATURES:

* **New Resource:** `turbot_saml_directory` ([#34](https://github.com/turbotio/terraform-provider-turbot/issues/34))
* **New Resource:** `turbot_google_directory` ([#39](https://github.com/turbotio/terraform-provider-turbot/issues/39))

## 1.0.0-beta.2 (September 18, 2019)

FEATURES:

* **New Data Source:** `turbot_resource` ([#20](https://github.com/turbotio/terraform-provider-turbot/issues/20))
* **New Resource:** `turbot_local_directory` ([#14](https://github.com/turbotio/terraform-provider-turbot/issues/14))
* **New Resource:** `turbot_local_directory_user` ([#26](hhttps://github.com/turbotio/terraform-provider-turbot/issues/26))
* **New Resource:** `turbot_profile` ([#16](https://github.com/turbotio/terraform-provider-turbot/issues/16))

BUG FIXES:

* resource/turbot_policy_setting: when searching for existing policy setting before creation, ignore default setting. ([#9](https://github.com/turbotio/terraform-provider-turbot/issues/9))

ENHANCEMENTS:

* `resource/turbot_folder` : remove error when creating folder with existing name and parent. This is permitted. ([#12](https://github.com/turbotio/terraform-provider-turbot/issues/12))
* `resource/turbot_policy_setting` : add default value of "required" for precedence property.  ([#13](https://github.com/turbotio/terraform-provider-turbot/issues/13))

## 1.0.0-beta.1 (September 13, 2019)

ENHANCEMENTS:

* `resource/turbot_mod` : support version ranges, plan shows changes if a new version has been published ([#6](https://github.com/turbotio/terraform-provider-turbot/issues/6))

FEATURES:

* **New Resource:** `turbot_resource` ([#7](https://github.com/turbotio/terraform-provider-turbot/issues/7))

## 1.0.0-beta.0 (September 12, 2019)

FEATURES:

* **New Resource:** `turbot_mod` ([#1](https://github.com/turbotio/terraform-provider-turbot/issues/1))
* **New Resource:** `turbot_folder` ([#2](https://github.com/turbotio/terraform-provider-turbot/issues/2))
* **New Resource:** `turbot_policy_setting` ([#3](https://github.com/turbotio/terraform-provider-turbot/issues/3))
* **New Data Source:** `turbot_policy_value` ([#4](https://github.com/turbotio/terraform-provider-turbot/issues/4))
