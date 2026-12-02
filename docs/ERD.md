# NEXORA — Entity Relationship Diagrams

**Status:** diagram target dan ringkasan schema. Identity/RBAC pada bagian pertama mengikuti definisi migration `backend/migrations/20261129173255_create_identity_rbac.up.sql`; status penerapannya pada database tidak diverifikasi di sini. Domain lainnya tetap rancangan sampai migration tersedia. Detail Authentication ada di [`AUTHENTICATION_DESIGN.md`](AUTHENTICATION_DESIGN.md), sedangkan tipe dan nullability ada di [`DATABASE_DESIGN.md`](DATABASE_DESIGN.md). Internal `BIGINT UNSIGNED` PKs digunakan untuk join. `UK (a,b)` adalah satu unique komposit.

## Identity & RBAC (MVP; teams are future)

```mermaid
erDiagram
    DEPARTMENTS o|--o{ USERS : groups
    USERS ||--o{ AUTH_SESSIONS : owns
    AUTH_SESSIONS o|--o{ AUTH_SESSIONS : replaces
    USERS ||--o{ USER_ROLES : assigned
    ROLES ||--o{ USER_ROLES : includes
    ROLES ||--o{ ROLE_PERMISSIONS : grants
    PERMISSIONS ||--o{ ROLE_PERMISSIONS : maps
    DEPARTMENTS {
        bigint id PK
        varchar code ascii_bin UK
        varchar name
        boolean is_active
        datetime deleted_at
    }
    USERS {
        bigint id PK
        char public_id UK
        varchar email ascii_bin UK
        varchar display_name utf8mb4
        varchar password_hash
        boolean must_change_password DEFAULT FALSE
        varchar status
        bigint department_id FK
        datetime last_login_at
        datetime deleted_at
    }
    AUTH_SESSIONS {
        bigint id PK
        char public_id UK
        bigint user_id FK
        char family_id CHAR(36) ascii_bin
        char token_hash CHAR(64) ascii_bin UK
        datetime expires_at
        datetime revoked_at
        bigint replaced_by_session_id FK
        datetime last_used_at
    }
    ROLES {
        bigint id PK
        char public_id UK
        varchar code ascii_bin UK
        varchar name
        boolean is_system
    }
    PERMISSIONS {
        bigint id PK
        varchar code ascii_bin UK
        varchar description
    }
    USER_ROLES {
        bigint user_id PK, FK
        bigint role_id PK, FK
        bigint granted_by_user_id FK
        datetime created_at
    }
    ROLE_PERMISSIONS {
        bigint role_id PK, FK
        bigint permission_id PK, FK
        datetime created_at
    }
    TEAMS {
        bigint id PK
        char public_id UK
        varchar code ascii_bin UK
        varchar name
        bigint department_id FK
        boolean is_active
        datetime deleted_at
    }
    TEAM_MEMBERS {
        bigint id PK
        bigint team_id FK
        bigint user_id FK
        datetime joined_at
        datetime left_at
        bigint added_by_user_id FK
    }
    DEPARTMENTS o|--o{ TEAMS : contains
    TEAMS ||--o{ TEAM_MEMBERS : has
    USERS ||--o{ TEAM_MEMBERS : joins
```

`DEPARTMENTS` is an MVP table for optional organization context. Its `code` is canonical lowercase ASCII with `CHARACTER SET ascii COLLATE ascii_bin` and is unique. The relationship means each user has zero or one department, while each department has zero or many users. `users.department_id` is `BIGINT UNSIGNED NULL` with `ON DELETE RESTRICT`; application operations cannot assign inactive or soft-deleted departments. Department does not grant permissions, restrict ticket/asset visibility, or drive automatic ticket routing. MVP filtering/reporting uses the user's current department; department transfer history and ticket department snapshots are not available. `TEAMS` and `TEAM_MEMBERS` remain future scope.

Identifier normalization occurs in the application before storage; unique constraints are the final defense. Email is trimmed, fully lowercased, and internationalized domains are converted to IDNA ASCII; MVP accepts ASCII local-parts only. Department, role, permission, ticket-category, priority, and status codes are lowercase ASCII; asset tags and ticket numbers uppercase ASCII; public UUIDs are canonical lowercase UUIDv4; opaque session-token hashes are lowercase hexadecimal SHA-256. Unique ASCII identifiers use explicit `CHARACTER SET ascii COLLATE ascii_bin`. Names and descriptions use `utf8mb4` and preserve capitalization; display names, descriptions, and narrative content are not unique identifiers. Unique identifiers on soft-deleted records remain reserved and cannot be reused in MVP.

The ticket-priority seed uses codes `p1`-`p4` and display names `P1`-`P4`. Ticket-status display names are Open, In Progress, Waiting for Requester, Resolved, and Closed; their stable codes are lowercase ASCII. Detailed transition rules remain an open decision; SLA and configurable workflow are future scope.

`family_id` is `CHAR(36) CHARACTER SET ascii COLLATE ascii_bin`; `token_hash` is `CHAR(64) CHARACTER SET ascii COLLATE ascii_bin`. `AUTH_SESSIONS` has `UNIQUE(user_id,family_id,id)` and a self-FK `(user_id,family_id,replaced_by_session_id) -> (user_id,family_id,id)`, ensuring a replacement belongs to the same user and family. No team-level permission model is recommended for MVP.

Identity fields above reflect the applied migration; Authentication behavior (token entropy/hash, expiry, idle timeout, rotation, reuse detection, cookies, and revocation) remains planned and is specified in `AUTHENTICATION_DESIGN.md`. The migration does not create `audit_logs`, does not constrain `users.status` values, and `roles` has no `deleted_at` column.

MVP roles are the seeded, controlled codes `administrator`, `agent`, and `requester`. The deterministic migration seed creates role and permission definitions; stable permission codes do not depend on display names. Runtime cannot create/delete permission definitions. Administrator can assign/revoke only these three roles and cannot edit built-in role-permission mappings through UI. Target policy requires auditing all role assignments; `audit_logs` schema/writer is not yet implemented and must precede those operations. Administrator role changes require adequate audit records. A multi-role user's effective permissions are the union of all assigned roles; higher roles are not restricted by lower roles. Authorization of each resource is enforced by service layer.

| Permission | `administrator` | `agent` | `requester` |
|---|:---:|:---:|:---:|
| `users.manage` | ✓ |  |  |
| `roles.assign` | ✓ |  |  |
| `departments.manage` | ✓ |  |  |
| `departments.read` | ✓ | ✓ |  |
| `tickets.create` | ✓ | ✓ | ✓ |
| `tickets.read_all` | ✓ | ✓ |  |
| `tickets.read_own` | ✓ |  | ✓ |
| `tickets.update` | ✓ | ✓ |  |
| `tickets.assign` | ✓ | ✓ |  |
| `tickets.transition` | ✓ | ✓ |  |
| `tickets.priority.manage` | ✓ | ✓ |  |
| `tickets.comment.public` | ✓ | ✓ | ✓ |
| `tickets.comment.internal` | ✓ | ✓ |  |
| `ticket_lookup.manage` | ✓ |  |  |
| `assets.read` | ✓ | ✓ |  |
| `assets.manage` | ✓ | ✓ |  |
| `assets.assign` | ✓ | ✓ |  |
| `audit_logs.read` | ✓ |  |  |

`tickets.read_own` must check `requester_user_id`; `tickets.read_all` is only for Administrator and Agent. Requester cannot read internal comments and can post public comments only on owned tickets. Requester cannot update tickets or change official priority in MVP. Administrator and Agent handle tickets according to permission. Department never grants permissions or limits resources. Administrator cannot modify/delete audit history by virtue of the role, and normal MVP endpoints do not physically delete tickets. The last active Administrator cannot be disabled, deleted, or lose the administrator role. Backend enforces this invariant in transactions with suitable locking and audits role/status changes. Runtime has no `UPDATE` or `DELETE` on `AUDIT_LOGS`, `TICKET_EVENTS`, or `ARTICLE_VERSIONS`.

Migration prepares role and permission definitions but inserts no user with a default password. The first Administrator is created once using a dedicated CLI bootstrap to be implemented in the authentication phase. Email, display name, and password are entered interactively; password must not be a command-line argument, enter shell history, or be logged. Store an Argon2id encoded hash. Bootstrap fails closed if an Administrator already exists and atomically creates the user and `user_roles` assignment. No default username/password is allowed. Later accounts are created by an application administrator with a temporary password and `must_change_password=TRUE`; login then grants only restricted password-change access. After a successful change, the flag becomes `FALSE`. Ordinary accounts created by an administrator use the same temporary-password and forced-change process.

## ITSM & Ticketing (MVP + optional audit/notification)

```mermaid
erDiagram
    USERS ||--o{ TICKETS : requests
    USERS o|--o{ TICKETS : assigned_to
    TICKET_CATEGORIES o|--o{ TICKETS : categorizes
    TICKET_PRIORITIES ||--o{ TICKETS : prioritizes
    TICKET_STATUSES ||--o{ TICKETS : tracks
    TICKETS ||--o{ TICKET_COMMENTS : has
    USERS o|--o{ TICKET_COMMENTS : writes
    USERS o|--o{ TICKET_COMMENTS : redacts
    TICKETS ||--o{ TICKET_EVENTS : records
    TICKET_STATUSES o|--o{ TICKET_EVENTS : from_status
    TICKET_STATUSES o|--o{ TICKET_EVENTS : to_status
    USERS o|--o{ TICKET_EVENTS : acts
    USERS o|--o{ TICKET_EVENTS : from_assignee
    USERS o|--o{ TICKET_EVENTS : to_assignee
    TICKETS ||--o{ TICKET_ASSETS : links
    ASSETS ||--o{ TICKET_ASSETS : relates
    USERS ||--o{ NOTIFICATIONS : receives
    TICKET_STATUSES ||--o{ TICKET_STATUS_TRANSITIONS : source
    TICKET_STATUSES ||--o{ TICKET_STATUS_TRANSITIONS : destination
    TICKET_STATUS_TRANSITIONS ||--o{ TICKET_STATUS_TRANSITION_ROLES : allowed_roles
    ROLES ||--o{ TICKET_STATUS_TRANSITION_ROLES : may_use
    TICKETS ||--o{ TICKET_SLA_RECORDS : measures
    TICKET_CATEGORIES {
        bigint id PK
        char public_id UK
        varchar code ascii_bin UK
        varchar name utf8mb4
        bigint parent_id FK
        boolean is_active
        datetime deleted_at
    }
    TICKET_PRIORITIES {
        bigint id PK
        varchar code ascii_bin UK
        varchar name utf8mb4
        smallint rank UK
    }
    TICKET_STATUSES {
        bigint id PK
        varchar code ascii_bin UK
        varchar name utf8mb4
        boolean is_terminal
        smallint sort_order UK
    }
    TICKETS {
        bigint id PK
        char public_id UK
        varchar ticket_number ascii_bin UK
        bigint requester_user_id FK
        bigint assignee_user_id FK
        bigint category_id FK
        bigint priority_id FK
        bigint status_id FK
        varchar subject utf8mb4
        text description
        text resolution
        datetime resolved_at
        datetime closed_at
    }
    TICKET_COMMENTS {
        bigint id PK
        char public_id UK
        bigint ticket_id FK
        bigint author_user_id FK
        text body
        varchar visibility
        datetime created_at
        datetime redacted_at
        bigint redacted_by_user_id FK
    }
    TICKET_EVENTS {
        bigint id PK
        bigint ticket_id FK
        bigint actor_user_id FK
        varchar event_type
        bigint from_status_id FK
        bigint to_status_id FK
        bigint from_assignee_user_id FK
        bigint to_assignee_user_id FK
        json details_json
        datetime created_at
    }
    TICKET_ASSETS {
        bigint ticket_id PK, FK
        bigint asset_id PK, FK
        bigint linked_by_user_id FK
        datetime created_at
    }
    TICKET_SEQUENCES {
        varchar sequence_key PK
        bigint next_value
        datetime updated_at
    }
    NOTIFICATIONS {
        bigint id PK
        char public_id UK
        bigint user_id FK
        varchar event_type
        varchar source_type
        char source_public_id
        varchar title
        datetime read_at
        datetime created_at
    }
    TICKET_STATUS_TRANSITIONS {
        bigint id PK
        bigint from_status_id FK
        bigint to_status_id FK
        boolean is_active
    }
    TICKET_STATUS_TRANSITION_ROLES {
        bigint transition_id PK, FK
        bigint role_id PK, FK
        datetime created_at
    }
    TICKET_SLA_RECORDS {
        bigint id PK
        bigint ticket_id FK
        varchar policy_code
        datetime response_due_at
        datetime resolution_due_at
        datetime first_response_at
        datetime breached_at
    }
    AUDIT_LOGS {
        bigint id PK
        datetime occurred_at
        bigint actor_user_id FK
        varchar action
        varchar target_type
        char target_public_id
        varchar outcome
        json metadata_json
    }
```

`TICKET_SEQUENCES` is a transactional counter; the displayed relationship is conceptual (a ticket stores the resulting unique number, not a permanent FK to a particular counter row). `TICKET_STATUS_TRANSITIONS` and its role junction, `TICKET_SLA_RECORDS`, and `NOTIFICATIONS` are later scope, not MVP. A transition with no rows in `TICKET_STATUS_TRANSITION_ROLES` has no transition-specific role restriction; baseline authorization still applies. `AUDIT_LOGS` is cross-module and intentionally has no cascading relation to a ticket; `target_type + target_public_id` is a polymorphic reference, not a database FK.

## Ticket Attachments (future scope; not MVP)

```mermaid
erDiagram
    TICKETS ||--o{ TICKET_ATTACHMENTS : includes
    ATTACHMENTS ||--o{ TICKET_ATTACHMENTS : attached
    ATTACHMENTS {
        bigint id PK
        char public_id UK
        varchar storage_key UK
        varchar original_name
        varchar media_type
        bigint size_bytes
        char sha256
        bigint uploaded_by_user_id FK
        datetime deleted_at
    }
    TICKET_ATTACHMENTS {
        bigint ticket_id PK, FK
        bigint attachment_id PK, FK
        datetime created_at
    }
```

`ATTACHMENTS` and `TICKET_ATTACHMENTS` are future scope and excluded from MVP tables and migrations. Implement them only after private file storage is available and policies for file validation, size limits, retention, and file deletion have been established.

## Asset Management (MVP)

```mermaid
erDiagram
    ASSET_CATEGORIES ||--o{ ASSETS : classifies
    ASSET_STATUSES ||--o{ ASSETS : lifecycle
    ASSETS ||--o{ ASSET_ASSIGNMENTS : assignment_history
    USERS ||--o{ ASSET_ASSIGNMENTS : assigned_user
    USERS o|--o{ ASSET_ASSIGNMENTS : assigned_by
    ASSETS ||--o{ TICKET_ASSETS : related_to
    TICKETS ||--o{ TICKET_ASSETS : references
    ASSET_CATEGORIES {
        bigint id PK
        char public_id UK
        varchar code ascii_bin UK
        varchar name utf8mb4
        bigint parent_id FK
        boolean is_active
        datetime deleted_at
    }
    ASSET_STATUSES {
        bigint id PK
        varchar code ascii_bin UK
        varchar name utf8mb4
        boolean is_terminal
    }
    ASSETS {
        bigint id PK
        char public_id UK
        varchar asset_tag ascii_bin UK
        varchar name utf8mb4
        bigint category_id FK
        bigint status_id FK
        varchar manufacturer
        varchar model
        varchar serial_number
        varchar location
        date purchase_date
        date warranty_until
        datetime deleted_at
    }
    ASSET_ASSIGNMENTS {
        bigint id PK
        bigint asset_id FK
        bigint user_id FK
        bigint assigned_by_user_id FK
        datetime assigned_at
        datetime returned_at
    }
    TICKET_ASSETS {
        bigint ticket_id PK, FK
        bigint asset_id PK, FK
        bigint linked_by_user_id FK
        datetime created_at
    }
    TICKETS {
        bigint id PK
        char public_id UK
        varchar ticket_number ascii_bin UK
    }
```

## Knowledge Base & AI (later phases)

```mermaid
erDiagram
    KNOWLEDGE_CATEGORIES o|--o{ ARTICLES : categorizes
    USERS ||--o{ ARTICLES : creates
    ARTICLES ||--o{ ARTICLE_VERSIONS : revises
    ARTICLE_VERSIONS o|--o| ARTICLES : current_version_same_article
    USERS ||--o{ ARTICLE_VERSIONS : authors
    ARTICLES ||--o{ ARTICLE_TAGS : tagged
    KNOWLEDGE_TAGS ||--o{ ARTICLE_TAGS : labels
    ARTICLES ||--o{ ARTICLE_ACCESS : controls
    USERS o|--o{ ARTICLE_ACCESS : user_grant
    ROLES o|--o{ ARTICLE_ACCESS : role_grant
    USERS ||--o{ AI_CONVERSATIONS : owns
    AI_CONVERSATIONS ||--o{ AI_MESSAGES : contains
    AI_CONVERSATIONS o|--o{ AI_TOOL_EXECUTIONS : context
    USERS ||--o{ AI_TOOL_EXECUTIONS : requests
    AI_TOOL_EXECUTIONS ||--o| AI_APPROVAL_REQUESTS : approval
    USERS o|--o{ AI_APPROVAL_REQUESTS : requested_approver
    USERS o|--o{ AI_APPROVAL_REQUESTS : decision_maker
    USERS ||--o{ RAG_DOCUMENTS : uploads
    RAG_DOCUMENTS ||--o{ RAG_DOCUMENT_ACCESS : controls
    USERS o|--o{ RAG_DOCUMENT_ACCESS : user_grant
    ROLES o|--o{ RAG_DOCUMENT_ACCESS : role_grant
    RAG_DOCUMENTS ||--o{ RAG_DOCUMENT_CHUNKS : splits
    RAG_DOCUMENT_CHUNKS ||--o{ RAG_EMBEDDINGS : embeds
    AI_MESSAGES ||--o{ AI_MESSAGE_CITATIONS : cites
    RAG_DOCUMENTS o|--o{ AI_MESSAGE_CITATIONS : document_source
    RAG_DOCUMENT_CHUNKS o|--o{ AI_MESSAGE_CITATIONS : chunk_source
    ARTICLES o|--o{ AI_MESSAGE_CITATIONS : article_source
    ARTICLE_VERSIONS o|--o{ AI_MESSAGE_CITATIONS : version_source
    KNOWLEDGE_CATEGORIES {
        bigint id PK
        char public_id UK
        varchar code UK
        varchar name
        bigint parent_id FK
        datetime deleted_at
    }
    ARTICLES {
        bigint id PK
        char public_id UK
        varchar slug UK
        bigint category_id FK
        varchar status
        bigint created_by_user_id FK
        bigint current_version_id FK
        datetime published_at
        datetime deleted_at
    }
    ARTICLE_VERSIONS {
        bigint id PK
        bigint article_id FK
        int version_number
        varchar title
        mediumtext body
        bigint created_by_user_id FK
        datetime created_at
    }
    KNOWLEDGE_TAGS {
        bigint id PK
        varchar code UK
        varchar label
    }
    ARTICLE_TAGS {
        bigint article_id PK, FK
        bigint tag_id PK, FK
    }
    ARTICLE_ACCESS {
        bigint id PK
        bigint article_id FK
        bigint user_id FK
        bigint role_id FK
    }
    AI_CONVERSATIONS {
        bigint id PK
        char public_id UK
        bigint user_id FK
        varchar title
        varchar status
        datetime deleted_at
    }
    AI_MESSAGES {
        bigint id PK
        bigint conversation_id FK
        bigint sequence_no
        varchar role
        mediumtext content
        varchar provider_code
        varchar model_code
        datetime redacted_at
    }
    AI_TOOL_EXECUTIONS {
        bigint id PK
        char public_id UK
        bigint conversation_id FK
        bigint requested_by_user_id FK
        varchar tool_code
        varchar status
        json arguments_json
        text result_summary
        datetime started_at
        datetime finished_at
    }
    AI_APPROVAL_REQUESTS {
        bigint id PK
        char public_id UK
        bigint execution_id FK
        bigint requested_approver_user_id FK
        bigint decision_by_user_id FK
        varchar status
        datetime requested_at
        datetime expires_at
        datetime decided_at
    }
    RAG_DOCUMENTS {
        bigint id PK
        char public_id UK
        varchar title
        varchar storage_key UK
        char sha256
        varchar status
        bigint uploaded_by_user_id FK
        json metadata_json
        datetime deleted_at
    }
    RAG_DOCUMENT_ACCESS {
        bigint id PK
        bigint document_id FK
        bigint user_id FK
        bigint role_id FK
        datetime created_at
    }
    RAG_DOCUMENT_CHUNKS {
        bigint id PK
        bigint document_id FK
        int chunk_index
        mediumtext content
        int page_number
        char content_sha256
    }
    RAG_EMBEDDINGS {
        bigint id PK
        bigint chunk_id FK
        varchar embedding_provider
        varchar embedding_model
        int dimensions
        varchar vector_ref
        longblob embedding_blob
    }
    AI_MESSAGE_CITATIONS {
        bigint id PK
        bigint message_id FK
        bigint document_id FK
        bigint chunk_id FK
        bigint article_id FK
        bigint article_version_id FK
        smallint citation_order
    }
```

`ARTICLE_VERSIONS` has composite unique keys `(article_id,version_number)` and `(article_id,id)`; the latter supports `ARTICLES (id,current_version_id) -> ARTICLE_VERSIONS (article_id,id)`, ensuring the selected current version belongs to that article. Create both tables, then add the circular current-version FK with `ALTER TABLE`. `AI_MESSAGES.sequence_no` is unique only with `conversation_id`; `RAG_DOCUMENT_CHUNKS.chunk_index` only with `document_id`. These are composite unique keys; none of the sequence values is globally unique.

`ARTICLE_ACCESS` and `RAG_DOCUMENT_ACCESS` each require exactly one nullable principal FK and have separate unique constraints `(article_id,user_id)` / `(article_id,role_id)` and `(document_id,user_id)` / `(document_id,role_id)`. MariaDB permits multiple NULLs in unique indexes; CHECK enforces XOR principal presence and service validation is also required. These NULLs are intentional alternatives protected by XOR. `AI_MESSAGE_CITATIONS` requires a complete document/chunk pair XOR a complete article/version pair. Composite FKs `(document_id,chunk_id)` to `RAG_DOCUMENT_CHUNKS(document_id,id)` and `(article_id,article_version_id)` to `ARTICLE_VERSIONS(article_id,id)` ensure each child belongs to the declared parent; supporting parent composite unique keys are specified in the data dictionary. `RAG_EMBEDDINGS` requires exactly one of `vector_ref` and `embedding_blob`, and `dimensions > 0`; CHECK constraints and service validation both apply. Validate the behavior against MariaDB 10.11.20 before those future migrations. The current-version FK is added after both circularly related tables exist.

For asset assignment, all assign/return/reassign operations transact, lock the parent asset with `SELECT ... FOR UPDATE`, check active history, and atomically update history and asset status. `ticket_assets` is the sole ticket-to-asset relationship; tickets have no `asset_id` field. Core FK deletion rules are `RESTRICT`; nullable attribution-only user FKs use `SET NULL`; `CASCADE` is limited to junction/link rows without independent meaning. Ticket comments and history rows are retained by restricting deletion of their ticket. Comment redaction retains the row and replaces sensitive content under policy; `redacted_by_user_id` is nullable and uses `ON DELETE SET NULL`. Ticket event actor is nullable/SET NULL; status and assignee references are RESTRICT to preserve event meaning. `ticket_events`, `article_versions`, and `audit_logs` are append-only for runtime: runtime has `SELECT` + `INSERT` only and no `UPDATE`/`DELETE` on these tables.

Embedding data is metadata plus optional opaque blob/reference; there is no MariaDB native vector column assumed. Authorization is evaluated against the source document/article on every retrieval and citation read.
