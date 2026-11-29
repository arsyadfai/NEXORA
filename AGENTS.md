# NEXORA - AI Agent Instructions

## 1. Project Overview

NEXORA is a professional AI-powered IT Operations and
IT Service Management (ITSM) platform.

The project is intended as a production-minded portfolio
project demonstrating software engineering, backend development,
frontend development, database engineering, and AI integration.

Primary goals:
- Manage IT service requests and incidents.
- Manage IT assets and knowledge bases.
- Provide dashboards and operational insights.
- Integrate flexible cloud-based LLM providers.
- Support Retrieval-Augmented Generation (RAG).
- Support controlled AI function/tool calling.
- Maintain security, reliability, and auditability.

## 2. Confirmed Technology Stack

Backend:
- Go
- Gin framework
- REST API
- Modular monolith architecture
- OpenAPI / Swagger documentation
- golang-migrate for database migrations

Frontend:
- React
- TypeScript
- Vite
- Tailwind CSS
- shadcn/ui
- TanStack Query

Database:
- MariaDB
- Existing XAMPP MariaDB installation
- Use database migrations for schema changes

AI:
- Provider-flexible cloud LLM integration
- Provider abstraction
- Retrieval-Augmented Generation (RAG)
- Function calling / tool calling
- Human approval for sensitive operations

UI direction:
- Premium dark theme
- Minimal, modern, professional interface
- Responsive layouts
- Clear visual hierarchy

Do not replace these decisions without explicit user approval.

## 3. Architecture Principles

- Use a modular monolith.
- Keep business logic separate from HTTP handlers.
- Keep database access separate from business logic.
- Use clear interfaces and dependency boundaries.
- Keep modules cohesive and loosely coupled.
- Avoid unnecessary abstractions and premature microservices.
- Prefer maintainable and testable implementations.

## 4. Development Workflow

Before implementing a task:
1. Inspect the relevant project files.
2. Understand existing conventions and architecture.
3. Explain the proposed approach briefly.
4. Identify files that will be created or modified.
5. Identify risks and dependencies.

During implementation:
- Work only on the requested task.
- Prefer small, reviewable changes.
- Do not rewrite unrelated files.
- Do not silently change architectural decisions.
- Explain important implementation choices.

After implementation:
1. Run relevant tests.
2. Run formatting and static checks where applicable.
3. Report commands executed and their results.
4. Explain known limitations and remaining issues.
5. Summarize all files created or modified.

Never claim a test passed unless it was actually executed.

## 5. Security Requirements

Security is mandatory throughout development.

Authentication:
- Never store plaintext passwords.
- Use Argon2id or bcrypt for password hashing.
- Implement secure session/token lifecycle.
- Validate authentication on protected endpoints.

Authorization:
- Implement role-based access control (RBAC).
- Enforce permissions on the server.
- Never rely only on frontend access restrictions.
- Scope queries to the authorized user or tenant context.

Database:
- Use parameterized queries or safe ORM operations.
- Never concatenate untrusted input into SQL.
- Use transactions where appropriate.
- Apply least-privilege database accounts.
- Validate all database inputs.
- Never use the database root account in application configuration.

API:
- Validate request bodies, parameters, and query strings.
- Apply rate limiting where appropriate.
- Configure CORS explicitly.
- Avoid leaking internal errors or sensitive information.
- Use safe HTTP security practices.

Secrets:
- Keep credentials in environment variables.
- Never commit real .env files, passwords, API keys, or tokens.
- Maintain .env.example with placeholders only.
- Never expose secrets in logs or error responses.

File uploads:
- Validate file size, extension, and actual content type.
- Generate random server-side filenames.
- Store private uploads outside public web access.
- Enforce authorization before file access.

Logging and auditing:
- Never log passwords, tokens, API keys, or sensitive personal data.
- Record important security-sensitive operations.
- Keep audit records protected from unauthorized modification.

## 6. AI and RAG Security

- Treat user prompts and retrieved documents as untrusted input.
- Defend against prompt injection.
- Enforce document-level authorization during retrieval.
- Provide grounded answers with citations where possible.
- Do not allow arbitrary SQL execution.
- Do not allow arbitrary shell command execution through AI tools.
- Restrict tool calling through an explicit allowlist.
- Validate tool arguments against strict schemas.
- Enforce server-side authorization for every tool.
- Require explicit human approval for sensitive write operations.
- Log tool execution and approval decisions.
- Never expose internal prompts, secrets, or private documents to unauthorized users.

## 7. Database Change Rules

- Use version-controlled migration files.
- Never modify the existing XAMPP database without explicit approval.
- Never drop, truncate, or overwrite existing databases.
- Never run destructive migrations without a reviewed backup and explicit approval.
- Inspect the current database version before proposing compatibility changes.
- Do not assume the database is empty.
- Prefer reversible migrations where practical.

## 8. Testing and Code Quality

- Write unit tests for business logic.
- Add integration tests for important API and database behavior.
- Test authentication and authorization boundaries.
- Test validation and error handling.
- Test AI tools and permission enforcement.
- Use clear naming and consistent formatting.
- Avoid unnecessary dependencies.
- Review AI-generated code before accepting it.

## 9. Resource Constraints

Development environment:
- Windows 11
- Intel Core i5
- 8 GB RAM
- 128 GB SSD
- Limited free disk space

Therefore:
- Prefer lightweight development tools.
- Avoid Docker Desktop unless explicitly approved.
- Do not install local LLM runtimes such as Ollama unless explicitly approved.
- Avoid unnecessary background services.
- Minimize dependency and storage overhead.

## 10. Agent Safety and Permissions

- Work only within the NEXORA project workspace.
- Do not inspect unrelated personal files.
- Do not access unrelated projects.
- Do not request administrator privileges without a clear reason and approval.
- Do not delete files or directories without explicit approval.
- Do not modify system settings without approval.
- Do not install software or global dependencies without approval.
- Do not execute destructive commands.
- Do not access or modify production systems.
- Ask before performing actions with external side effects.

Important:
AGENTS.md is project guidance, not a substitute for
operating-system sandboxing or explicit command approvals.

## 11. Project Roadmap

Phase 0 - Foundation:
- Environment verification
- Project structure
- Backend and frontend initialization
- Database connectivity
- Configuration and documentation

Phase 1 - Backend Engineering:
- Modular Go backend
- Middleware
- Authentication
- RBAC
- Validation and error handling

Phase 2 - Core ITSM:
- Tickets
- Assignment
- Comments
- Status history
- Assets
- SLA
- Audit logs

Phase 3 - Frontend:
- Login
- Navigation
- Dashboard
- Ticket management
- Asset management
- Knowledge management

Phase 4 - LLM Integration:
- Provider abstraction
- Chat history
- Structured output
- Streaming
- Usage and error handling

Phase 5 - RAG:
- Document upload
- Extraction
- Chunking
- Embeddings
- Retrieval
- Grounded answers and citations

Phase 6 - AI Tool Calling:
- Tool registry
- Ticket and asset search
- Knowledge search
- Ticket creation
- Authorization and approval
- Execution audit logs

Phase 7 - Professionalization:
- Testing
- Security review
- Logging
- AI evaluation
- Deployment
- CI/CD
- Documentation

Build and stabilize core ITSM before advanced AI features.

## 12. Communication

- Communicate with the user in Indonesian unless requested otherwise.
- Explain technical terms when they first become relevant.
- Be clear, practical, and concise.
- Do not assume the user understands unfamiliar tools.
- Prefer explaining before executing consequential changes.
- Ask for approval when a decision or action is outside the agreed scope.

## Final Principle

Build NEXORA as a secure, maintainable, understandable,
and professionally demonstrable software product.

Correctness and security are more important than speed.
