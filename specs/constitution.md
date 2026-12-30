# Project Constitution

## Immutable Constraints

The system SHALL use Go 1.26+ for all backend code.

The system SHALL store secrets in Vault only.

The system MUST NOT commit `.env` files, secret values, or credentials to version control.

The system SHALL require minimum 80% test coverage.

## Technology Boundaries

The system SHALL use PostgreSQL for persistent storage.

The system SHALL use OpenFGA for authorization decisions.

The system SHALL NOT use MongoDB or other databases.

The system MAY use Casbin for fine-grained authorization in specific domains.

The system MAY use Redis for caching.

The system MAY use RabbitMQ for message queue processing.

## Security Requirements

The system SHALL NOT log tokens, passwords, private keys, or other secrets.

The authorization service SHALL validate the bot token before processing `X-Telegram-User-Id`.

The authorization service SHALL map the Telegram user ID from `X-Telegram-User-Id` to an internal user ID before OpenFGA checks.

The authorization service SHALL use the resolved internal user ID for OpenFGA checks and authorization audit records.

The authorization service SHALL process `X-Telegram-User-Id` only when it is received through the trusted bot → web-server → authorization-service request chain.

The authorization service SHALL reject requests with an invalid or expired bot token before querying the application database or OpenFGA.

The authorization service SHALL reject malformed or missing `X-Telegram-User-Id` before querying OpenFGA.

`decision_id` SHALL NOT be treated as an authorization proof unless decision verification is explicitly implemented.

`decision_id` SHALL be a well-formed UUID referencing authorization metadata from an approved trusted component.

Until decision verification is implemented, the service SHALL validate the presence and format of `decision_id` but SHALL NOT use it as proof of authorization.

## Architecture Principles

The system SHALL open and finish one check_decision audit event per request including early failures. Record verified identities, correlation, time, versions, decision_id, checks_count, allowed_count, denied_count and per-check details by check_id as available. Keep computed outcomes if the single insert fails and include target_is_owner when evaluated.

The system SHALL log authentication, validation, identity-resolution, idempotency, and infrastructure failures without logging secrets.

The system SHALL return authorization decisions as `allow` or `deny` and SHALL NOT delegate authorization decisions to clients.

Clients SHALL submit 1–100 independent checks for one subject. Completed requests SHALL return ordered results with check_id, result/allow and a reasons array per check after saving one complete row with full reasons. No aggregate allow or partial response is permitted. The reasons array is empty unless include_reasons is true.

Reason codes SHALL describe only checks actually performed.

The authorization check API SHALL use the action-to-object-and-relation mapping defined in `specs/auth-service/spec.md`.

For `member:*` actions, the target user UUID SHALL be supplied in `resource.id`; `target_user_id` is its audit field name.

For `member:add` and `member:edit` actions, `role` SHALL be required.

For member authorization audit records, the system SHALL record the checked OpenFGA object and relation, `target_user_id`, and the requested role when applicable.

Every completed decision SHALL require a successful OpenFGA call. Shared space creation reads the pinned model. Other operations check the relevant relationship. For personal space creation, check the verified user’s has_personal_space relation with higher consistency and allow creation only when the relation is absent.

The system SHALL NOT cache authorization decisions unless an explicit cache and invalidation design is approved.

The system SHALL use the exact OpenFGA object type and relation mapped to each action.

The system SHALL NOT authorize note or reminder operations on an existing object using only `space_id`.

The system SHALL use OpenFGA for space, note, reminder, and member authorization.

The system MAY use Casbin for domain-specific authorization rules that are not expressible in OpenFGA.

Casbin usage SHALL be explicitly documented and SHALL NOT duplicate OpenFGA authorization logic.

The legacy `politics` service SHALL NOT be used as an authorization source.

The `internal/service/politics` package is legacy and SHALL NOT be used by new code.

The internal/service/enforcer package SHALL provide immutable Casbin field policy after OpenFGA permission checks, without a separate role source.

Field-policy model and rules SHALL be embedded in the binary and SHALL allow only note text/title, reminder remind_at/title and space name.

## Resource Synchronization Idempotency (future separate task)

The following requirements are not implemented by BZ-167. The user explicitly deferred the full reservation/replay/TTL/recovery mechanism to a separate task. The existing idempotency_key is metadata only.


Every `UpdateResourceRequest` SHALL be processed under an idempotency scope owned by the authenticated service client.

The idempotency scope SHALL contain the service-client identity and `idempotency_key`.

The service SHALL atomically reserve an idempotency key before writing tuples to OpenFGA.

The service SHALL calculate and persist a canonical fingerprint of the complete request payload, excluding transport-only metadata that is not part of the operation semantics.

The service SHALL persist the complete successful `UpdateResourceResponse` before making the result available for replay.

An identical retry SHALL return the persisted `UpdateResourceResponse` only when the reservation is completed. If the reservation is still active, the retry SHALL return HTTP 409 `idempotency_in_progress` without waiting for the owner. In both cases the retry SHALL emit its own HTTP request audit event, create no new authorization decision and make no OpenFGA call.

A retry with the same scoped idempotency key and a different fingerprint SHALL return HTTP 409 Conflict. The service SHALL record exactly one terminal operational HTTP audit event for the rejected attempt, create no new authorization decision and perform no OpenFGA write.

Only the request that successfully reserves an idempotency key may execute the corresponding OpenFGA write.

The service SHALL define and enforce an idempotency record TTL.

Expired idempotency records SHALL NOT be replayed and SHALL become available for a new request after expiration according to the configured retention policy.

The idempotency store and the OpenFGA write operation SHALL provide an explicit failure and recovery policy. The system SHALL NOT claim atomicity between PostgreSQL and OpenFGA unless a transactional-outbox or equivalent recovery mechanism is implemented.

If the OpenFGA write succeeds but persisting the completed idempotency response fails, the reservation SHALL remain in a recoverable state.

A recovery worker or reconciliation process SHALL determine whether the OpenFGA write was applied before allowing a retry.

The service SHALL NOT blindly repeat the OpenFGA write while the result of the previous attempt is unknown.

## Error Contracts

Successful authorization decisions and authorization denials SHALL use the Authorization Response Contract in `specs/auth-service/spec.md`.

Infrastructure failures, including OpenFGA unavailability, SHALL use the Error Response Contract and SHALL NOT be required to contain `result` or `allow`.

Idempotency conflicts SHALL use the Error Response Contract and SHALL return HTTP 409 Conflict.

## Code Quality

All handlers SHALL have table-driven unit tests.

All public functions SHALL have documentation comments.

All externally visible request contracts SHALL be validated before external side effects are performed.

Idempotency logic SHALL have table-driven tests for replay, payload conflict, concurrent reservation, and TTL expiration.

## CI/CD Requirements

All commits SHALL pass `make lint` validation.

All pull requests SHALL have passing tests.

All changes to the OpenFGA model SHALL update `specs/auth-service/spec.md` and tests.

All changes to authorization action mappings SHALL update `specs/auth-service/spec.md`, handlers, and tests.

CI checks SHALL validate the canonical specification at `specs/auth-service/spec.md`.
## Space Privacy

Personal is a built-in system space: only its owner can access it and its contents. No user, including the owner, can delete the space or manage its membership. Records inside it remain editable/deletable according to their own actions. For an existing space, the trusted type SHALL be read from OpenFGA and clients SHALL omit space_type. A space:create request SHALL provide the proposed resource.attributes.space_type. Unknown/conflicting types fail closed. Shared retains the existing role hierarchy; only the space owner may rename or delete shared.
