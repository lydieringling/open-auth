# OpenAuth integration guide (v2 / v3)

Sign-in, admission and session controls use v2. Subject display data, organization directory access and the independent data streams use v3. Confirm the session policy of the registration before implementing an integration.

## Sign-in and account binding

1. Register an exact callback, choose a session policy and keep the OIDC client secret separate from the application credential. Use partial mapping and no directory access for application-managed sign-in.
2. Start a server-side authorization code flow with PKCE S256, state and nonce. Validate the callback, exchange the code and verify the ID token signature, issuer, audience, expiry and nonce.
3. For each sign-in or binding confirmation, send the new access token to `POST /v2/application/admissions` with the application credential and a unique idempotency key. Send `session_policy=autonomous` for application-managed sessions. Check the issuer, subject, registration, policy and expiry before committing the local transaction.
4. Identify the user by issuer and subject. Recheck local permissions and binding before issuing a session. Never claim existing accounts by matching names or email. The application decides whether to create, review or reject an unlinked account. For explicit linking, ask the user to sign in locally and confirm the link.
5. Test loss of eligibility, repeated callbacks, expired confirmations, credential rotation and local suspension. Keep local recovery and audit procedures available.

## Quick sign-in from My applications

Register the HTTPS launch URL that starts OIDC. Receive `open_auth_launch` there and use the bound nonce with `prompt=none`. Keep the reference out of logs and analytics. Verify the callback and call online admission just as for ordinary sign-in. Confirm any switch away from an existing local identity. Preserve the old session on cancellation or failure.

## Special accounts and identity checks

Classify people by actual duties. A maintenance account that approves orders is a business user. Apply the local sign-in rules in the manual, including to emergency accounts. Never substitute machine credentials for user proof. Group account holders have no standard directory entry. Complete mapping requires an authoritative match. Review or reject unknown account types if your policy depends on them.

## Optional directory access

Request only the roots and fields you need. Use lookup for known people and mirror for a local projection. Apply a complete snapshot before processing incremental changes. Verify stable person IDs and preserve historical relationships. Before switching to complete mapping, pause writes, drain outstanding transactions, resolve unmapped people and confirm your review against the current scope version. Resume only after updating the projection.

## Optional display data

Platform profile data is optional display information available to both session policies. Display name, avatar thumbnail and account time zone have independent grants. Use `iss + sub` for identity linking and the appropriate admission and local permission checks for access decisions.

1. Ask the system administrator to select the display fields needed under Integration settings. Directory mirror display names have a separate grant for personnel provisioning.
2. Take `sub` from a successful admission. From the business backend, use the current registration's application credential to call `GET /v3/application/subjects/{sub}`. Keep the credential on the backend.
3. Render `display_name` as text, falling back to the application's own name. Decode `avatar_thumbnail` as JPEG and use the default avatar if unavailable or invalid. Use `time_zone` for the user's preferred display of instants, falling back to the application default. Exchange instants in UTC and preserve the agreed business time zone for day boundaries.
4. Use the latest successful response to update each display field and verify its fallback behavior when missing. See [Display data](/v2/public/integration/protocol.md#display-data).

## [Refresh and clean up display data](#optional-time-zone)

For on-demand queries, read the subject again when a fresh value is needed. To maintain a local projection, request a `platform_profile` subscription separately and follow [Member sharing and subscriptions](/v2/public/integration/protocol.md#member-sharing-and-subscriptions) for rereading and acknowledging changes. The subscription is a subset of read grants, with `display_name`, `avatar` and `time_zone` for the respective fields.

Test withdrawal of each individual grant, including omitted response fields, narrowed subscription coverage and cleanup of old projections. Test changes to the display name, avatar replacement and removal, time zone changes and their fallback behavior. Admission rules continue to govern current eligibility.

## Member event consumer example

Check the available versions on `GET /v2/application/status`. For a registration with a complete mirror, check `GET /v3/application/streams/personnel/status`. To look up a verified hire date, POST `{"person_id":"00000000-0000-4000-8000-000000000001"}` to the same stream’s `/read` endpoint. Use `personnel.fields.employment_start.value` only when its state is `verified`.

Subscriptions require separate grants. Start a baseline, page through the authorized keys and read each with the returned epoch and authorization version. Pull and commit consecutive changes before acknowledging. Check readiness, revocation, scope and freshness before using the projection. Keep separate progress for every stream.
