# Authentication and access architecture

**Status:** First draft

Oshe Pay is invite-only. The back office serves Oshe Pay staff across merchants. Each merchant portal operates within one tenant. Authentication establishes who the user is. Membership and permissions determine what they can access. Merchant onboarding determines when the tenant can transact.

## Module boundaries

Start with an Auth module in the existing Go modular monolith, backed by PostgreSQL. The back office and all merchant users share one portal at `oshepay.com.ng`. They use the same sign-in and activation entry points. The application uses the authenticated membership to open the Oshe Pay back office or the corresponding merchant workspace. All merchants use the same hostname.

| Module | Owns |
| --- | --- |
| Auth | User identities, credentials, sessions, invitations, memberships, role assignments, and authorization decisions |
| Merchant | Tenant records and merchant lifecycle |
| Onboarding | Versioned KYB flows, required information, submissions, review, and the decision that onboarding is complete |
| Notification | Invitation email queuing, delivery, and delivery status |
| Payments and operations | Tenant-scoped business data and enforcement of transaction eligibility and action permissions |

## Roles and entry paths

| Role | Scope | Entry and authority |
| --- | --- | --- |
| `SUPER_ADMIN` | Bootstrap only | Initial Oshe Pay super admin can issue the first back-office invitation. Retire the bootstrap role before opening normal back-office operations. |
| `OSHE_PLATFORM_USER` | Oshe Pay back office | Highest ongoing platform role. Can invite merchants. Other back-office access is governed by explicit permissions. |
| Back-office staff roles | Oshe Pay back office | Join by invitation. Permissions govern actions across merchants, including viewing transactions and routing, managing chargebacks, and managing refunds. |
| `MERCHANT_PLATFORM_ADMIN` | One merchant | The first merchant invitee becomes the sole holder of this role for that merchant. Can invite teammates and assign permitted merchant roles. |
| Merchant staff roles | One merchant | Join by invitation. Permissions apply within that merchant. |

Proposed bootstrap behavior is a one-time setup command and an invitation restricted to the first `OSHE_PLATFORM_USER`. Issuing the invitation moves bootstrap into a pending state. An expired or revoked invitation can be replaced while bootstrap is pending. Successful redemption closes bootstrap permanently. Model the bootstrap authority separately from the runtime role catalog. After bootstrap, back-office invitations require an explicitly authorized platform user.

## Invitation and account activation

1. An authorized Oshe Pay user creates a merchant invitation with the future admin's primary email, country, and business registration status (`registered` or `unregistered`). Validate those inputs against a supported KYB flow before issuing the invitation.
2. Auth records the intended recipient, invitation type, role, expiry, and merchant onboarding inputs on the pending invitation. The proposed design creates the tenant on redemption. The first notification therefore uses platform scope. Invitations for teammates of an existing merchant use that tenant's scope.
3. Auth commits the invitation and its email request in the same PostgreSQL transaction through Notification's `EnqueueTx`. Notification uses the existing invitation template and delivers the email asynchronously. Delivery status has no effect on access.
4. The recipient opens the link on `oshepay.com.ng`, enters their phone number, and creates a password. Use the email stored on the invitation as the identity being invited. Opening the link displays the activation page. A successful form submission consumes the invitation.
5. In one transaction, lock and validate the invitation, create the tenant and its initial KYB case for a first-merchant invitation, create or bind the identity, assign the invited membership, and mark the invitation redeemed. A unique database constraint enforces at most one `MERCHANT_PLATFORM_ADMIN` per merchant. Concurrent redemption must commit at most once. If any write fails, the pending invitation remains usable until expiry.
6. The merchant admin can sign in, access onboarding, and invite teammates immediately. Teammate invitations carry the existing tenant ID and an authorized merchant role. Use the same invitation and redemption mechanism for back-office users, with platform-scoped membership.

Use random, single-use invitation tokens with a stored digest in Auth. The delivery queue necessarily holds the invitation URL while the email is pending. Apply the queue's existing handling for sensitive payloads and exclude tokens and URLs from logs and analytics. Proposed resend behavior is to revoke the old token and enqueue a replacement atomically.

## Data model

| Record | Key data and constraints |
| --- | --- |
| User | ID, normalized email with a uniqueness constraint, phone, password hash, account status |
| Membership | User ID, scope, merchant ID for tenant scope, membership status. Enforce one membership per user and scope. |
| Role assignment | Membership ID and role ID. Enforce scope compatibility and protect the merchant admin role from ordinary role changes. |
| Invitation | Type, email, issuer or bootstrap origin, target scope, nullable merchant ID, intended role, token digest, expiration, terminal state, and merchant onboarding inputs where applicable |
| Session | Opaque token digest, user, selected membership, expiry, and revocation time |
| KYB case | Merchant ID, country, registration status, flow version, stage state, and onboarding status. Owned by Onboarding. |

The proposed model allows one identity to hold multiple memberships and binds each portal session to a single membership. If an invitation targets an existing identity, require proof of control of that account before adding a membership. Never replace its credentials through invitation redemption.

## Sign-in and request authorization

For the shared web portal, start with server-side sessions and opaque identifiers in HTTPS-only, HttpOnly cookies. Define idle and absolute expiry, invalidate sessions on logout, and enforce CSRF protection for browser mutations. Store password hashes using a password-specific hashing function and rate-limit sign-in and invitation verification. Read current membership status and permissions when authorizing requests so a removed role or disabled membership takes effect on subsequent requests.

For merchant requests, derive the tenant from the authenticated membership and constrain every business query and mutation to it. For back-office requests, authorize the action against the user's platform permissions, then apply the merchant filter required by that operation. When issuing invitations or assigning roles, enforce the caller's permission and the allowed target roles on the server. Audit bootstrap, invitation issuance and redemption, role changes, and membership revocation with actor, target, and scope.

## Backend-driven KYB

Select a flow for the country and registration status captured at invitation time. Pin a flow version when creating the onboarding case. The Onboarding API returns the current stage, its field definitions, completion state, and available actions. The portal renders the response and submits stage data. Onboarding validates required fields and transitions on the server, including review where configured. A flow defines its own stage count and information requirements.

Merchant sign-in and team management are available while onboarding is in progress. Every merchant transaction entry point, including API integrations, must check merchant eligibility before admitting a transaction. The application derives eligibility from the authoritative merchant onboarding state. UI state and session claims alone cannot grant transaction access.

## Decisions to confirm

- Confirm sign-in with email and password, whether activation starts a session automatically, and whether phone ownership must be verified. Phone collection and password creation during first merchant activation are required.
- Define session lifetimes, whether multiple sessions are allowed, MFA, and account recovery. Scope the first-party session cookie to `oshepay.com.ng`.
- Confirm how roles are delegated in the back office, how ownership can be recovered or transferred while keeping one merchant admin, and how multi-membership users select their scope.
- Confirm country and registration rules, KYB review states, and who can change a merchant's onboarding inputs after an invitation is issued.
- Validate the proposed flow response and stage submission contract against `omnipro-merchant-portal` before implementation.

[Platform overview](overview.md) · [Notification architecture](notification.md)
