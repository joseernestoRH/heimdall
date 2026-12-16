# Exclusive AWS maintenance for monitor quotas

**T010, plan only.** No policy or role is provisioned here. An approved AWS
staging exercise is still required before release. A scan is not a snapshot,
even with consistent reads. Old binaries do not honor the migration lock, so
block their writes **before** the first migration read and throughout recovery.

## Required table policy

Review [the example JSON](maintenance-policy.example.json) for the target
account. Replace the example `Resource` with the exact monitors `TableArn` from
`DescribeTable`, and `aws:PrincipalArn` with the dedicated migration **IAM role**
ARN, including its path, in the same partition and account. Never use a session
ARN, an application role, a wildcard role, an index ARN or a table prefix.
For role sessions, `aws:PrincipalArn` is the role ARN. The exception grants no
permissions; the only statement denies writes to every other principal,
including current, old and future application roles. No time, network, tag,
owner or other conditions may weaken it.

The action set covers item writes, `BatchWriteItem`, the underlying
`PutItem`/`UpdateItem`/`DeleteItem` authorizations for `TransactWriteItems`,
PartiQL insert/update/delete permissions for single, batch and transaction
APIs, and starting bulk puts into the existing table. API operation names
such as `TransactWriteItems` and `ExecuteTransaction` are not substitutes for
those IAM permissions. Require the exact template: JSON formatting, object
key order and action order may vary; duplicate keys, extra statements or
conditions, missing actions and alternate policy forms fail closed.

## Operator gates (separate approval required)

1. **Separate identities.** Restrict the migration role's trust and pass-role
   rights to the reviewed one-shot job; no application, legacy task, human
   session or unrelated job may share or assume it. Permit one short-lived
   migration session at a time. Grant `dynamodb:DescribeTable` and
   `dynamodb:GetResourcePolicy` on the exact monitors ARN plus only required
   migration data/checkpoint operations on their specific resources. Neither
   application nor migration roles may change IAM, pass this role, change
   table policies, enable TTL/replication, start bulk operations, delete or
   replace tables. Reserve policy changes for a distinct, audited maintenance
   administrator. Freeze automation and administrative changes during the run.
   The verifier checks the exception, **not** session identity or trust policy.
2. **Pre-fence and drain.** Verify PITR and recovery plans. Disable old writers'
   write permissions and restart paths independently of the table policy.
   Stop and drain API, scheduler, worker tasks, scripts, retries and in-flight
   transactions. Verify there are no pending or running bulk jobs, replication,
   restore activity or asynchronous TTL deletes; TTL must be disabled on
   monitors. These service-side effects are not excluded by a principal deny.
   Record evidence; do not proceed if a writer or a session is unaccounted for.
3. **Install and verify before starting.** Have the administrator review the
   existing policy and preserve its protections; if replacing it would remove
   required safeguards, stop. Use a revision precondition for any approved
   change. Capture the resulting revision. Wait for IAM and DynamoDB propagation
   and confirm repeatedly that the exact policy and revision are visible and
   old writers are denied. In separately approved staging, demonstrate denials
   on synthetic data for each write path and the dedicated role's intended
   access. Confirm resource-policy support for all actions, including
   `StartBulkPutItems`, in the target Region. If unsupported or unverified,
   **block release**, do not shorten the list. A fixed delay or one successful
   policy read is not proof of propagation.
4. **Keep the fence stable.** Use the same trusted regional AWS client and
   physical table for policy checks and data operations. `VerifyMaintenancePolicy`
   performs only `DescribeTable` and `GetResourcePolicy`. It requires an active,
   identified, non-global table and returns the opaque policy revision. Pin it
   at start and compare it as a string on resume, between pages and before
   completion. Never substitute a fresh revision for a checkpoint's revision.
   Reads are eventually consistent, not atomic with writes. Maintain the
   independent IAM restrictions and change freeze even when checks pass.
   On failure, unexpected writes or lost continuity, keep the application
   stopped and the fence in place. Re-establish exclusivity and require a
   reviewed fresh reconciliation if prior counts could be stale.
5. **Retire old writers first.** Verify final counts and completion evidence.
   Permanently retire legacy write grants, task revisions and rollback paths,
   and revoke or wait out old sessions. Terminate the migration session.
   Only then may the administrator conditionally retire the maintenance deny
   against the pinned revision and restore reviewed protections. Allow
   propagation before starting only the quota-aware version under its separate
   role. Do not roll back to an unfenced old writer.

Offline tests use the example and an in-memory SDK HTTP mock. They do not
prove AWS policy acceptance, effective permissions, propagation or drain.
DynamoDB Local is not evidence for this gate.

References: [GetResourcePolicy consistency](https://docs.aws.amazon.com/amazondynamodb/latest/APIReference/API_GetResourcePolicy.html),
[DynamoDB permissions](https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazondynamodb.html),
[transaction authorization](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/transaction-apis-iam.html),
[IAM principal ARN](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html#condition-keys-principalarn).
