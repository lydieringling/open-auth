## [Account and sign-in](#identity)

### Getting started

1. Choose Register, select a base and department, verify your email and submit. Use Check request to track approval.
2. Once approved or provisioned, follow the activation email to set a password. If you received a one-time code, choose Use action code.
3. Sign in with your username, alias or verified email. Use Forgot password or contact an administrator if you cannot receive email.

Cross-base accounts open My applications. System administrators manage activation, freezing and credential recovery.

### Profile and time zone

Edit your display name, avatar, phone and time zone in My profile. Your avatar has the same audience as your display name. Standard accounts manage passwords, email and aliases under Sign-in and security. Cross-base users manage aliases in My profile. Changing or removing an alias requires your current password.

Employee numbers are optional. Use 1–64 letters (A–Z), digits, dots, underscores or hyphens. Surrounding spaces are trimmed and leading zeros preserved. Numbers are unique across bases regardless of case. Frozen and disabled accounts retain their numbers. Editing or clearing releases the previous number. Authorized applications may display it. It is self-reported and cannot establish identity, binding or permissions.

Previous sign-in shows the last successful authentication before this session in your account time zone. It stays empty without reliable history. Failed attempts, refreshes, renewals and quick sign-in using an existing session do not advance it.

Retry a failed profile load without leaving the page. Review conflicting changes before keeping or discarding your draft. Reloading the browser loses unsaved changes. Save your work at the 15- and 5-minute session warnings. After reauthentication, re-enter passwords and codes.

Time zone defaults to `Asia/Shanghai`. Choose an offset for ambiguous daylight saving times. Business dates use the agreed business time zone. Hire dates do not shift.

### Messages and audit

Select the bell for recent messages and select again to see all. Messages cover requests, account changes and reactivation. Verified email can receive freeze and final approval notices. Search My audit history by date and category. Some older records lack field details.

## [Organizations and people](#organization)

### Membership

Check the organization path before applying. Standard users may belong to several organizations within one base. Joining adds a membership. Transferring replaces the selected membership. Leaving ends it. Resign from administrative duties separately.

Submit changes in My requests. Filter by progress and open a request to see steps and outcomes. Return to the first page if a cursor expires. Check My applications after changes take effect.

### Approvals

Select your acting organization and open Approvals. System administrators use System administration. Check the applicant, target, deadline, expected changes and both sides of transfers. Enter the reason and submit. If the request changed, refresh before proceeding. All required steps must complete before changes take effect.

### Rosters and positions

Browse active organizations in your base. You can see your own rosters. Open rosters show direct members’ display names and avatars to members of the same base. Roster history tracks effective dates and corrections. Account suspension is separate.

Base administrators can search positions by code or name. Organization administrators assign labels to direct memberships. Labels expire with membership and confer no permissions.

View your hire date in My profile. Standard accounts default to their creation date at UTC+08:00. Authorized supervisors can edit dates and filter rosters by range.

## [Using and managing applications](#applications)

### Launch an application

Search My applications by name, base or granting organization. Filter by base, sort by name or recent launch and star favorites. Icons load as you scroll, with a fallback for missing images. Hover over a card to review grant sources and quick sign-in status. Select the application icon to keep the details open and scroll through them on a small screen.

Select the blue title to use quick sign-in when available. The platform checks eligibility and the application decides whether to start a session. You may need to link an existing account first. Otherwise, the title opens the application site. The link at the bottom always opens the site directly. If launch fails, check your identity and base, refresh eligibility and retry. Contact your administrator if an application is missing.

### Registration and grants

System administrators select the base, callback, optional launch URL, mapping and grants. Deliver client secrets and application credentials separately. Enable display name, avatar thumbnail, employee number and time zone independently under Integration settings. All default to off. Display names also support admission and change delivery. Other fields are read per subject. Original avatars are unavailable.

Organization administrators distribute grants to organizations or members within their scope. The application manages its own roles.

## [Application integration](#integration)

### Mapping and directory access

| Level | Person mapping | Directory access |
| --- | --- | --- |
| L1 | Partial, optional linking | None |
| L2 | Partial | Exact lookup |
| L3 | Partial, may retain local users | Mirror |
| L4 | Complete, verified by another authorized source | None |
| L5 | Complete | Exact lookup |
| L6 | Complete | Mirror |

### Special accounts and local sign-in

Business administrators who approve requests or edit business records follow the same mapping rules as other staff. Platform administration grants no application role. A maintenance account used solely for recovery may use an authorized maintenance entry. If it also approves orders, business rules apply.

- Platform-managed L4–L6 require every active business user to be verified. Choose `disabled` or `maintenance`.
- Platform-managed L1–L3 also allow `unmapped`. Mapped users remain under central sign-in and session controls.
- Application-managed L1 uses `all`. The application controls binding, password access and roles.
- Define activation conditions, owner, scope, audit and follow-up for bootstrap and emergency accounts. Registration limits still apply. Machine credentials cannot stand in for user proof.

### Session policy

Platform management is the default. Implement online OIDC and admission, then renewal, revocation and reconciliation. Application management is selected at registration for L1 only. The platform checks each new sign-in. The application controls access and sessions.

An application can provision and link an account, request approval or deny an unlinked login. A visible card does not guarantee approval. If linking is required, sign in to the application locally and follow its instructions to link your account.

Application-managed registrations have no heartbeat, renewal or session revocation delivery. Pausing or closing blocks new sign-ins. Disable the local account in the application to stop local access. For directory sync use authorized snapshots and incremental transactions from the same watermark. Request hire dates separately and keep the stable person key and calculation basis.
