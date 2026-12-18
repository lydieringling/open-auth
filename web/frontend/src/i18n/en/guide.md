# OpenAuth v2 integration guide

## Sign-in and account binding

1. Register an exact callback, choose a session policy and keep the OIDC client secret separate from the application credential. Use partial mapping and no directory access for application-managed sign-in.
2. Start a server-side authorization code flow with PKCE S256, state and nonce. Validate the callback, exchange the code and verify the ID token signature, issuer, audience, expiry and nonce.
3. For each sign-in or binding confirmation, send the new access token to `POST /v2/application/admissions` with the application credential and a unique idempotency key. Send `session_policy=autonomous` for application-managed sessions. Check the issuer, subject, registration, policy and expiry before committing the local transaction.
4. Identify the user by issuer and subject. Recheck local permissions and binding before issuing a session. Never claim existing accounts by matching names or email. The application decides whether to create, review or reject an unlinked account. For explicit linking, ask the user to sign in locally and confirm the link.
5. Test loss of eligibility, repeated callbacks, expired confirmations, credential rotation and local suspension. Keep local recovery and audit procedures available.

## Quick sign-in from My applications

Register the HTTPS launch URL that starts OIDC. Receive `open_auth_launch` there and use the bound nonce with `prompt=none`. Keep the reference out of logs and analytics. Verify the callback and call online admission just as for ordinary sign-in. Confirm any switch away from an existing local identity. Preserve the old session on cancellation or failure.

## Special accounts and identity checks

Classify people by actual duties. A maintenance account that approves orders is a business user. Apply the local sign-in rules in the manual, including to emergency accounts. Never substitute machine credentials for user proof. Cross-base users have no standard directory entry. Complete mapping requires an authoritative match. Review or reject unknown account types if your policy depends on them.

## Optional directory access

Request only the roots and fields you need. Use lookup for known people and mirror for a local projection. Apply a complete snapshot before processing incremental changes. Verify stable person IDs and preserve historical relationships. Before switching to complete mapping, pause writes, drain outstanding transactions, resolve unmapped people and confirm your review against the current scope version. Resume only after updating the projection.

## Optional display data

Enable selected fields in Integration settings. Query the admitted subject using the application credential. Render names and employee numbers as text. Treat the latter as unverified and preserve leading zeros. Decode thumbnails as JPEG and use a fallback when absent or invalid. Remove stale data on loss of access. Test independent revocation of each field.

## Optional time zone

Read `time_zone` when needed. Fall back to the application default when omitted. Exchange instants in UTC and retain the agreed business time zone for day boundaries.

## Member event consumer example

Follow the protocol to initialize the baseline. Load saved progress on each iteration. The store atomically checks the epoch, replaces the subject or membership, and records the sequence. Delete null memberships. Watermarks only advance progress. Do not acknowledge failures.

```js
// post(path, body) calls /v2/application/members/ and rejects non-2xx.
const cursor = { stream_epoch: saved.epoch }
const page = await post("pull", cursor)
let seq = BigInt(page.acked_seq)
for (const e of page.events ?? []) {
  if (BigInt(e.seq) !== seq + 1n) throw Error("gap")
  if (BigInt(e.seq) > BigInt(saved.seq)) {
    let value
    switch (e.type) {
      case "profile_changed":
      case "profile_refresh":
        value = await readSubject(e.sub, { "X-Member-Epoch": saved.epoch })
        break
      case "membership_changed":
        value = (await post("history", { ...cursor, membership_id: e.membership_id })).memberships?.[0] ?? null
        break
      case "watermark": break
      default: throw Error("unknown event")
    }
    await store.replaceAndCheckpoint(saved.epoch, e, value)
  }
  seq++
}
if (seq > BigInt(page.acked_seq)) await post("ack", { ...cursor, ack_seq: String(seq) })
```
