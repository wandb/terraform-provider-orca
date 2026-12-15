## 0.1.0 (Unreleased)

FEATURES:

- provider: Add the `normalize_selector` function.
- resource/ctrlplane_policy: Add `require_verification_passed` to the `environment_progression` block.

BREAKING CHANGES:

- resource/ctrlplane_deployment_variable_value: The import ID is now `<variable_id>/<value_id>`; a bare value ID is rejected. The variable is needed to resolve the deployment before the first read. Existing state is unaffected.

BUG FIXES:

- resource/ctrlplane_deployment_variable: Send `deployment_id` when deleting a variable.
- resource/ctrlplane_deployment_variable_value: Send the `deployment_id` of the variable's deployment on every read, create, update and delete. The deployment is looked up from `variable_id`, so there is no schema change and existing state keeps working.

NOTES:

- Engines that include WB-39836 authorize the deployment variable and deployment variable value RPCs per deployment and reject requests without `deployment_id` with `PermissionDenied`. The first provider release after v2.2.1 is the minimum version for those engines; it also works with older engines, which ignore the field.
