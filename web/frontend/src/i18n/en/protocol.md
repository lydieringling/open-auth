# OpenAuth application protocol v2

English reference. Use View original for the authoritative protocol and detailed error and recovery rules.

## Clients and identity

Discover endpoints from the configured issuer. One registration binds one OIDC client and one API audience. Store client secrets and application credentials separately on the server. Use authorization code with PKCE S256, exact redirects, state and nonce. Only `openid` is supported. UserInfo exposes only `sub`. Bind identities by `iss + sub`.

## Optional quick sign-in

Accept `open_auth_launch` at the registered endpoint. Submit the bound nonce and `prompt=none` at authorization. Complete normal verification and online admission before creating a session.

## Admission and sessions

Use the current application credential at `/v2/application`. Registration policy defaults to `managed`. Explicit `autonomous` requires partial mapping and no directory access.

| Method and suffix | Purpose |
| --- | --- |
| POST /heartbeat | Report instance name and verify registration and credential state |
| POST /admissions | Submit access token, policy and optional lifetime with Idempotency-Key |
| POST /admissions/renew | Submit an unexpired admission reference for a fresh decision |
| GET /status | Check registration, policy, credential expiry and applicable delivery progress |
| GET /subjects/{sub} | Check eligibility, cutoff, type and authorized display fields |
| GET /branding | Read display name, logo availability and branding version |
| PUT or DELETE /branding/logo | Change the logo using If-Match and Idempotency-Key |

Admission returns issuer, subject, account type, registration ID, policy, stream epoch, admitted sequence, reference, confirmation and expiry. Use 8–128 ASCII letters, digits, dots, underscores or hyphens for the key. Managed sessions retain original watermarks and absolute expiry. Reject admissions preceding an immediate cutoff. During disconnection stop new sign-ins and renewals and continue enforcing known revocations.

### Application-managed sessions

Use a direct code exchange for each binding, ordinary sign-in and quick sign-in. Refresh is unsupported. Submit `session_policy` explicitly. Mismatches return 403 SESSION_POLICY_MISMATCH. Lifetime is fixed at 120 seconds. Only the original transaction may retry with the same token, key, registration and recovery generation. A different key for that token returns 409 IDEMPOTENCY_CONFLICT. Consume a valid decision once. Later revocation does not retroactively invalidate this transaction. Expiry or cancellation requires restarting.

Admission authorizes an attempt. Check local binding and permissions independently. The application controls existing sessions, local access and logout. Loss of eligibility stops new unified sign-ins. Renewal, heartbeat, security event delivery and reconciliation return 403 SESSION_POLICY_UNSUPPORTED.

## Account type

Successful admissions, retries and managed renewals include `account_kind`. A previously admitted subject is queryable only by that registration. Unknown subjects return 404. The type is present only with an enabled registration and client and current eligibility. It requires no field grant. Neither `standard` nor `cross_base` conveys a role, base or platform authority. Older clients may ignore the field. Type-dependent clients must reject or review missing and unknown values. Tokens, UserInfo, directory, events and reconciliation are unchanged.

## Display data

Each grant defaults to off. Subject queries return `sub`, `eligibility` and `instant_cutoff`. Discard stale display data when a field disappears.

| Field | Grant | Use |
| --- | --- | --- |
| display_name | sync_display_name | Plain text, also used in admission and updates |
| avatar_thumbnail | sync_avatar | Base64 JPEG thumbnail only |
| employee_number | sync_employee_number | Optional self-reported string for display only |
| time_zone | sync_time_zone | Account IANA zone, default Etc/GMT-8 |

Logos accept JPEG or PNG up to 256 KiB and 1024 pixels per side. Use the strong ETag for writes. Missing or stale preconditions return 428 or 412 respectively.

## Events and reconciliation

Managed clients use decimal strings for versions, sequences and watermarks. Persist contiguous security events before acknowledgment. Stop on unknown event types or versions. Apply subject and registration cutoffs. Under `/events`, POST to `/pull` with stream epoch and acknowledged sequence (limit 100), then `/ack`. Reconcile on initialization, reconnect, scheduled review or gaps using `/reconcile` and `/reconcile/ack`. Complete the consistent snapshot within 15 minutes. Replay covers seven days. Rebuild on RECONCILE_REQUIRED. On STALE_EPOCH reauthenticate by heartbeat and obtain a new baseline. APP_CREDENTIAL_INVALID blocks use of the affected credential. USER_PROOF_INVALID concerns the individual authorization attempt.

## Application directory

Directory access defaults to none. Managed registrations can request lookup or mirror independently of person mapping. Under `/directory`, use `/status` to verify the current scope. Submit a known issuer and subject to `/lookup` for exact verification. Mirror clients stage `/snapshots` pages from zero before acknowledgment and then apply consecutive `/events/pull` groups durably before acknowledging receipts. Use `person_id` for people and issuer plus subject for sign-in. Boundary parents are null. Hire date is a separately authorized calendar date or null, omitted without permission. Submit mapping review with the current scope version only after checking all active people. Stop using stale projections on epoch change. Resume interrupted snapshots from the first unpersisted page while the epoch remains valid.

## Member sharing and subscriptions

A system administrator replaces `member_sharing` via registration `configure`. Omit to preserve, send {} to revoke. Both session policies can opt into `profile_events` for previously admitted, currently eligible subjects with at least one field grant. Removing the last field disables profile events. Display name updates now use `profile_changed`. Old queued name events become security watermarks. Enable the new feed and rebuild to migrate. Autonomous clients retain partial + none and acquire no heartbeat, renewal or security reconciliation duties.

Only managed registrations can independently read membership history. Grant 1–64 exact `history_org_ids` without descendants, an inclusive `history_from` and optionally an exclusive `history_until` (RFC 3339 with offset). Set `history_events` separately to subscribe. Former members are included regardless of admission. This does not grant directory or sign-in access.

Use the application Bearer credential and POST JSON under `/v2/application/members/`. Use one logical consumer per registration. Profile and history share a checkpoint independent of security and directory checkpoints. Versions and sequences are decimal strings. Missing arrays are empty. Default limit 50, maximum 100.

1. On initialization or rebuild only, POST `start` with {}. This replaces the epoch and backlog. Save `stream_epoch` and policy, begin an empty replica at zero and include that epoch in subsequent calls.
2. Include `X-Member-Sync: 1` on worker status checks. These checks, member endpoints and epoch-bound subject reads share a separate quota of 240 requests per registration per 10 seconds. Send `X-Member-Epoch: <stream_epoch>` for every single-subject read during replication. On 503 retain the old projection and retry without acknowledging. This prevents a temporary thumbnail failure from being treated as deletion. Ordinary display requests may omit the header. Page through `subjects` and/or `history` as subscribed, passing `next` back as `after` until absent. Read each subject via GET /v2/application/subjects/{sub}. History returns `memberships` with person_id, org_id, membership_id, clipped valid_from, optional valid_until and revision version. Standalone history reads may omit the epoch.
3. POST `pull` for contiguous events after acked_seq. Live baseline reads may overlap writes. Catch up through the first pull's committed_seq before activating the replica. Poll every 2–5 seconds when idle. Deduplicate by registration, epoch and seq. After durable contiguous processing POST `ack` with `ack_seq`. Retry lost acknowledgments in the same epoch. Never acknowledge gaps or unknown types.
4. `profile_changed` carries sub and changed_fields (display_name, employee_number, avatar, time_zone). `profile_refresh` signals admission or restored access. Replace the whole authorized subject projection, removing absent fields. Avatar maps to avatar_thumbnail. For `membership_changed`, requery history by membership_id, replace or delete on empty, and recompute the authorized old/new interval from org_id, from and optional until. A watermark advances progress only.
5. Unacknowledged replay lasts up to seven days or 10,000 records. Clear and rebuild on 409 STALE_EPOCH or RECONCILE_REQUIRED, including scope changes and recovery. Stop serving stale data on 401/403, purge revoked copies and restart after authorization returns. Back off on 429.
