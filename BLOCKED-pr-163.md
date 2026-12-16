## Kind: design

# PR #163 is superseded by #282; syncing it would downgrade vault

**Feedback:** abhiturbot asked to "resync to master". The review (b31b730) has no Blocking finding.

**Why I did not action it:** the conflict is not the bump's to resolve any more. #282 merged into master at 13:11 UTC on 2026-12-16 (before that request) and already moves `github.com/hashicorp/vault` to v1.21.0 (`vault/sdk` v0.20.0, Go 1.25.8), with the other vulnerable modules. This PR sets vault to v1.13.5. Keeping v1.13.5 on top of master would downgrade vault from 1.21.0 and put back the advisories #282 cleared. Taking master's `go.mod`, `go.sum` and `vendor/` instead leaves the PR with no change. Neither is a useful push, so I pushed nothing.

**Recommendation:** close #163 as superseded by #282 (`pgpkeys` is still vendored on master at vault 1.21.0). If a person wants it kept open, say what it should change that #282 did not.
