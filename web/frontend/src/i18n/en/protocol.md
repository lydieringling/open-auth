# OpenAuth application protocol (v2 / v3)

English reference. Session and admission operations use `/v2/application`. Subject, directory and data stream operations use `/v3/application`. Public guide and protocol source documents remain under `/v2/public/integration`. Use View original for the authoritative protocol and detailed error and recovery rules.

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
| GET /v3/application/subjects/{sub} | Check eligibility, cutoff, type and authorized display fields |
| GET /branding | Read display name, logo availability and branding version |
| PUT or DELETE /branding/logo | Change the logo using If-Match and Idempotency-Key |

Admission returns issuer, subject, account type, registration ID, policy, stream epoch, admitted sequence, reference, confirmation and expiry. Use 8–128 ASCII letters, digits, dots, underscores or hyphens for the key. Managed sessions retain original watermarks and absolute expiry. Reject admissions preceding an immediate cutoff. During disconnection stop new sign-ins and renewals and continue enforcing known revocations.

### Application-managed sessions

Use a direct code exchange for each binding, ordinary sign-in and quick sign-in. Refresh is unsupported. Submit `session_policy` explicitly. Mismatches return 403 SESSION_POLICY_MISMATCH. Lifetime is fixed at 120 seconds. Only the original transaction may retry with the same token, key, registration and recovery generation. A different key for that token returns 409 IDEMPOTENCY_CONFLICT. Consume a valid decision once. Later revocation does not retroactively invalidate this transaction. Expiry or cancellation requires restarting.

Admission authorizes an attempt. Check local binding and permissions independently. The application controls existing sessions, local access and logout. Loss of eligibility stops new unified sign-ins. Renewal, heartbeat, security event delivery and reconciliation return 403 SESSION_POLICY_UNSUPPORTED.

## Account type

Successful admissions, retries and managed renewals include `account_kind`. A previously admitted subject is queryable only by that registration. Unknown subjects return 404. The type is present only with an enabled registration and client and current eligibility. It requires no field grant. Neither `standard` nor `cross_base` conveys a role, base or platform authority. Older clients may ignore the field. Type-dependent clients must reject or review missing and unknown values. Tokens, UserInfo, directory, events and reconciliation are unchanged.

## Display data

Read visible platform profile fields from `GET /v3/application/subjects/{sub}` with the current application credential. The subject must have been admitted to this registration. Subject queries return `sub`, `eligibility` and `instant_cutoff`. If the registration and OIDC client are enabled and the subject remains eligible, the response returns each independently authorized field. All three grants default to off and are available with either session policy.

| Field | Grant | Use |
| --- | --- | --- |
| display_name | sync_display_name | Plain text. Use the local name when missing. Also available in authorized admissions, renewal and reconciliation responses. |
| avatar_thumbnail | sync_avatar | Base64 JPEG thumbnail, maximum side 56 pixels. Use a default avatar when missing or invalid. |
| time_zone | sync_time_zone | Account IANA zone, initial value `Etc/GMT-8`. Use the application's default when missing. |

Replace display data with the latest successful response and discard stale values when a field disappears. Use `iss + sub` for identity linking and the applicable admission and renewal for eligibility decisions. The platform profile stream supports separately granted subscriptions to a subset of read fields, with notifications for rereading changes. Exchange instants in UTC and keep business day boundaries in their configured business time zone.

Logos accept JPEG or PNG up to 256 KiB and 1024 pixels per side. Use the strong ETag for writes. Missing or stale preconditions return 428 or 412 respectively.

## Events and reconciliation

Managed clients use decimal strings for versions, sequences and watermarks. Persist contiguous security events before acknowledgment. Stop on unknown event types or versions. Apply subject and registration cutoffs. Under `/events`, POST to `/pull` with stream epoch and acknowledged sequence (limit 100), then `/ack`. Reconcile on initialization, reconnect, scheduled review or gaps using `/reconcile` and `/reconcile/ack`. Complete the consistent snapshot within 15 minutes. Replay covers seven days. Rebuild on RECONCILE_REQUIRED. On STALE_EPOCH reauthenticate by heartbeat and obtain a new baseline. APP_CREDENTIAL_INVALID blocks use of the affected credential. USER_PROOF_INVALID concerns the individual authorization attempt.

## Application directory

Directory access defaults to none. Managed registrations can request lookup or mirror independently of person mapping. Under `/v3/application/directory`, use `/status` to verify the current scope. Submit a known issuer and subject to `/lookup` for exact verification. Mirror clients stage `/snapshots` pages from zero before acknowledgment and then apply consecutive `/events/pull` groups durably before acknowledging receipts. Use `person_id` for people and issuer plus subject for sign-in. Boundary parents are null. Mirror display names require include_display_name. Personnel fields are served separately. Submit mapping review with the current scope version only after checking all active people. Stop using stale projections on epoch change. Resume interrupted snapshots from the first unpersisted page while the epoch remains valid.

## Member sharing and subscriptions

Use the registration credential at `/v3/application/streams/{stream}`. Configure `streams` on the registration, with `read` and a subset `subscribe`. Omit an unchanged stream or send an empty object to withdraw its authorization. The earlier v2 subjects, directory and members endpoints have retired. Login, admission and security delivery keep their existing paths.

| Stream | Coverage | Page and read key |
| --- | --- | --- |
| platform_profile | Eligible admitted subjects. Display name, avatar and time zone | subjects, sub |
| membership_history | Managed sessions, exact history_org_ids and a half-open window from inclusive to until exclusive | memberships, membership_id |
| personnel | Managed sessions, complete and ready mirror, purpose, expiry and personnel confirmation. Intersect exact org_ids or history_org_ids with the same direct membership | people, person_id |

Use GET status, then POST JSON for start, page, read, pull and ack. Supply the current authorization_version, predecessor epoch and Idempotency-Key for start. Repeat the identical request after a lost response. Supply the new epoch and authorization_version for every synchronization call. Online read omits both. Page with next as after and the same limit (default 50, maximum 100). Check protocol=v3. A personnel page includes coverage by person for authorized history. A personnel read may specify membership_id and either as_of or a completed window. Unless using as_of, follow next with after and the same query and limit for all history slices within 15 minutes. Replace only after all pages agree on version. On 409 discard the pages and restart. Preserve Shanghai business dates as dates.

Apply events from acked_seq + 1 in order. Replace the covered projection, then acknowledge the durable contiguous ack_seq as a decimal string, up to delivered_seq. Require matching registration, epoch, recovery_generation and authorization_version. Check directory_version, ready and gap for personnel. Rebuild on gaps in sequence, invalid epochs or seven-day expiry. On confirmed revocation remove the affected projection. Pause on temporary failures without clearing values or acknowledging failed work. Keep the other streams and security processing independent.

Require explicit acked_seq, delivered_seq, committed_seq, ready, gap, epoch and version fields in every successful sync response. A missing or null field blocks reads, acknowledgments and freshness updates. After registration closure, operators verify the registration ID and terminal state `closed` with an independent management session, purge each stream replica and record the result. Credential rotation or a network outage suspends use pending verification.

Personnel fields are staff_number, personnel_type, employment_start, employment_until, employment_status, position, contract_period and probation_period. Unauthorized fields are omitted. Distinguish unknown, unverified, verified, open and none. Files and review materials remain private.
