## Kind: design
Stop: a person outside the fleet: whether to close a revert that master no longer needs is a won't-fix call, and no merged precedent declines it.
Question: Should this revert be closed, now that master is green with the exemption feature kept?
Research done: master's latest Run Tests is green at f2a09f8 (#308 listed the four exemption builders and added the schema, and #303 is closed). master's apiClient/schema_check_test.go now names createExemptionMutation, deleteExemptionMutation, readExemptionQuery and updateExemptionMutation, which this revert deletes.
Options: Close this PR and keep turbot_exemption; or merge the base in and drop the feature (the merged tree would no longer compile in apiClient, so master would go red again).
Recommendation: Close this PR; the red it was opened to fix is already fixed, and merging it would remove the feature and break master. #309 is now redundant too.
If nobody answers: the PR stays open and unchanged, conflicting with master. Nothing is pushed.
