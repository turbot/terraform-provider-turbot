# Intake rules for turbot/terraform-provider-turbot

## What this product is
The Terraform provider for Turbot Guardrails. People use it to manage a Guardrails workspace as code: policy settings and packs, folders, grants, directories, mods, guardrails, notifications and exemptions.
- Promised today: what the pages under `website/docs` say, which the Terraform Registry publishes, and what `CHANGELOG.md` says a release does.
- A fault: something the docs or the changelog promise, or something that worked in an earlier release, does not work now. A feature: anything no release shipped and no doc promised, however it is worded.
- This repo's code: the provider, its Guardrails API client, its docs and its release build. The Guardrails server, its API and the mods live elsewhere, so a request only they can serve is not built here.

## Principles
- A person's data is never lost or shown to someone else: a change that could do either is judged before any other.
- Breaking changes, how the provider signs in, where secret values can appear, and releases wait for an owner, whoever raised the issue.
- A configuration that works today keeps working after an upgrade, with no change in its plan that the person did not ask for.
- A mistake in a configuration is refused at plan time, not at apply, when the provider can know it.
- A fix is made at its cause, in the code that is wrong, never in a workaround beside it.
- Fewer parts over more: prefer deleting or merging to adding.

## Patches we don't want
- A retry, a sleep or a longer timeout around a failure with no known cause.
- A special case for one account, workspace or issue, where a general fix would do.
- A second resource or argument for something the provider already does.
- Hiding a difference in the plan instead of reading or sending the value correctly.

## Areas
Resources and data sources, API client and sign-in, docs, tests, build and release

## Running issues
- **A breaking change waits for an owner.** That is removing or renaming a resource, data source or argument, changing a default, or making an existing configuration fail, plan a change or replace something.
- **How the provider signs in waits for an owner.** That is where its credentials and workspace come from, and which source wins when several are set.
- **Where a secret can appear waits for an owner.** That is a key, token or password shown in a plan, an output, a log or an error, or newly written to state. A fix that only hides a secret that shows today is not held.
- **Releases wait for an owner.** That is a version number, a release or its tag, how a release is built and signed, and the oldest Terraform, Guardrails or operating system version supported.
- These wait whoever raised the issue, and an owner's go, or taking the hold off, lets it run as written. A bug in one of them that makes something that should work, work, is not held.
- **A change to recorded expected output needs a person.** Hold an issue whose fix is to loosen `apiClient/testdata/provider.graphql`, the API schema the tests check requests against, so that a failing request passes. Adding the types a new resource uses passes.
