# NEXORA — Product & UI/UX Design Specification

- **Document:** Product Design & UI/UX Specification
- **Project:** NEXORA
- **Version:** 1.0
- **Status:** Initial Design Baseline
- **Design Direction:** Premium Enterprise
- **Theme:** Dark
- **Primary Accent:** Electric Cyan

---

## 1. Product Identity

### 1.1 Product Overview

NEXORA is an AI-powered IT Operations and IT Service Management (ITSM) platform designed to help organizations manage IT services, incidents, infrastructure assets, and organizational knowledge through a centralized workspace.

NEXORA combines conventional ITSM capabilities with AI-assisted operational intelligence.

The platform is designed to demonstrate professional software engineering, enterprise application design, database engineering, and secure AI integration.

### 1.2 Product Vision

To build an intelligent, secure, and unified IT operations platform that improves operational visibility, simplifies service management, and assists IT teams in making better decisions.

### 1.3 Core Value Proposition

- Centralized IT service and incident management.
- Structured IT asset management.
- Knowledge management and information retrieval.
- Operational dashboards and service insights.
- AI-assisted troubleshooting and recommendations.
- Context-aware document retrieval through RAG.
- Controlled AI actions through function calling and human approval.

### 1.4 Target Users

**IT Administrator**
- Manages users, roles, permissions, and system configuration.
- Monitors overall IT operations.

**IT Support / Technician**
- Handles incidents and service requests.
- Updates ticket progress and resolution.
- Manages assigned IT assets.

**IT Manager**
- Monitors operational performance.
- Reviews SLA compliance and service trends.
- Evaluates team performance.

**General Employee / Requester**
- Creates service requests.
- Tracks ticket progress.
- Searches knowledge articles.
- Interacts with the AI assistant.

---

## 2. Product Experience Principles

NEXORA must follow these principles:

1. Clarity over decoration.
2. Functionality over unnecessary visual complexity.
3. Consistency across all modules.
4. Security and privacy by design.
5. Data visualization must communicate meaningful information.
6. AI must assist users, not silently replace their decisions.
7. Important operations must provide clear feedback.
8. Every interface must remain understandable and accessible.

The interface must feel like a professional enterprise product rather than a generic admin dashboard template.

---

## 3. Information Architecture

### 3.1 Primary Navigation

The main application uses a hybrid layout consisting of a collapsible sidebar and a persistent topbar.

**Sidebar navigation:**

1. Overview
   - Dashboard

2. Service Management
   - All Tickets
   - My Tickets
   - Incidents
   - Service Requests

3. IT Operations
   - IT Assets
   - Asset Categories
   - Maintenance

4. Knowledge
   - Knowledge Base
   - Documents

5. Intelligence
   - AI Assistant
   - AI Conversation History

6. Analytics
   - Operational Reports
   - SLA Performance

7. Administration
   - Users
   - Roles & Permissions
   - System Settings
   - Audit Logs

Navigation items must be permission-aware. Users must not see or access modules they are not authorized to use.

### 3.2 Topbar

The topbar provides:

- Sidebar toggle.
- Breadcrumb navigation.
- Global search.
- Notification center.
- AI assistant shortcut.
- User profile menu.

The topbar should remain visually lightweight and must not compete with the primary content.

### 3.3 Navigation Behavior

- Sidebar expanded by default on desktop.
- Sidebar can collapse into an icon rail.
- Active navigation must be visually identifiable.
- Nested navigation must be grouped logically.
- Mobile navigation should use an accessible drawer.
- Navigation state must remain consistent across modules.

---

## 4. Core Modules and Interface Requirements

### 4.1 Dashboard

Purpose: Provide a high-level overview of IT service operations.

Main components:

- Total open tickets.
- Tickets awaiting assignment.
- Resolved tickets.
- SLA compliance.
- Ticket priority distribution.
- Ticket status distribution.
- Recent activities.
- Recent incidents.
- Operational trends.

Design requirements:

- Use clear KPI cards.
- Avoid excessive chart density.
- Prioritize actionable information.
- Use meaningful chart labels and legends.
- Provide appropriate empty and loading states.

### 4.2 Ticket Management

Purpose: Manage incidents and IT service requests.

Ticket list requirements:

- Ticket identifier.
- Subject.
- Requester.
- Assigned technician.
- Priority.
- Status.
- Category.
- Created date.
- SLA indicator.

Ticket detail requirements:

- Ticket information.
- Request description.
- Priority and status.
- Assignment information.
- Conversation and comments.
- Status history.
- Attachments.
- SLA information.
- Audit history where authorized.

Ticket creation must provide clear validation and confirmation.

### 4.3 IT Asset Management

Purpose: Maintain visibility of organizational IT assets.

Asset list:

- Asset identifier.
- Asset name.
- Category.
- Manufacturer.
- Model.
- Serial number.
- Assigned user.
- Location.
- Asset status.

Asset details:

- General information.
- Assignment history.
- Maintenance history.
- Related tickets.
- Asset lifecycle information.

### 4.4 Knowledge Base

Purpose: Centralize technical documentation and troubleshooting knowledge.

Features:

- Article listing.
- Category filtering.
- Search.
- Article details.
- Related articles.
- Publication status.
- Access permissions.

Knowledge content should be readable, searchable, and easy to maintain.

### 4.5 AI Assistant

Purpose: Provide context-aware assistance for IT operations.

Interface requirements:

- Conversational interface.
- Clear message separation.
- Markdown support for structured responses.
- Code block rendering.
- Source citations where available.
- Conversation history.
- Loading and streaming indicators.
- Error and retry states.
- Tool execution status.

AI-generated responses must distinguish verified information from suggestions.

Sensitive actions must require explicit user confirmation.

### 4.6 RAG Document Intelligence

Purpose: Enable AI to retrieve relevant information from authorized organizational documents.

Required interface elements:

- Document library.
- Upload status.
- Processing status.
- Document metadata.
- Retrieval source references.
- Access control indicators.

Retrieved content must respect document-level permissions.

### 4.7 AI Tool Calling

Purpose: Allow AI to execute approved operational actions.

Potential tools:

- Search tickets.
- Search assets.
- Search knowledge articles.
- Create ticket.
- Retrieve ticket details.

All tools must use an explicit allowlist, strict input validation, server-side authorization, and audit logging.

Write operations must require human approval where appropriate.

### 4.8 Analytics and Reporting

Purpose: Present operational insights.

Potential reports:

- Ticket volume trends.
- Resolution time.
- SLA compliance.
- Ticket priority distribution.
- Technician workload.
- Asset distribution.

Charts must communicate useful operational information rather than exist only for decoration.

### 4.9 Administration

Purpose: Manage platform configuration and access.

Features:

- User management.
- Role management.
- Permission management.
- System configuration.
- Audit log review.

Administrative controls must remain restricted to authorized users.

---

## 5. User Experience Flows

### 5.1 Authentication Flow

1. User opens the login page.
2. User enters credentials.
3. Frontend submits the authentication request.
4. Backend validates credentials and account status.
5. Backend establishes the appropriate authentication session.
6. User is redirected according to their permissions.

Authentication errors must not expose whether a particular password or account exists.

### 5.2 Ticket Creation Flow

1. User opens ticket creation.
2. User selects request category.
3. User enters subject and description.
4. User selects priority where permitted.
5. User submits the request.
6. Backend validates and creates the ticket.
7. User receives confirmation.
8. Ticket appears in the appropriate listing.

### 5.3 Ticket Resolution Flow

1. Technician opens an assigned ticket.
2. Technician reviews the request.
3. Technician updates status.
4. Technician adds comments or resolution details.
5. System records status history.
6. Ticket is marked resolved.
7. Requester can review the outcome.

### 5.4 AI Assistance Flow

1. User opens AI Assistant.
2. User submits a question.
3. Backend checks authentication and permissions.
4. AI processes the request using the configured provider.
5. RAG retrieves authorized supporting documents when necessary.
6. AI generates a grounded response.
7. Sources are displayed when available.
8. If a tool action is proposed, the user receives an approval request.
9. Approved actions are executed through authorized backend tools.
10. The result is recorded in the audit trail.

---

## 6. Visual Design System

### 6.1 Overall Direction

NEXORA uses a premium enterprise dark interface.

Visual characteristics:

- Dark charcoal surfaces.
- Restrained cyan accents.
- Clear typography.
- Subtle borders.
- Controlled shadows.
- Consistent spacing.
- Minimal decorative effects.

Avoid:

- Excessive gradients.
- Neon overload.
- Unnecessary glassmorphism.
- Excessive rounded cards.
- Too many competing accent colors.
- Decorative charts without meaningful information.

### 6.2 Color Palette

Initial design tokens:

| Token | Hex | Purpose |
|---|---|---|
| Background | #111827 | Main application background |
| Surface | #1F2937 | Primary surfaces |
| Surface Elevated | #273449 | Elevated cards and panels |
| Border | #374151 | Subtle separation |
| Primary | #0891B2 | Primary cyan accent |
| Primary Hover | #0E7490 | Hover state |
| Primary Soft | #164E63 | Subtle highlighted surfaces |
| Text Primary | #F9FAFB | Main text |
| Text Secondary | #9CA3AF | Supporting text |
| Text Muted | #6B7280 | Muted information |
| Success | #22C55E | Successful operations |
| Warning | #F59E0B | Warnings |
| Danger | #EF4444 | Errors and destructive actions |
| Info | #38BDF8 | Informational states |

Color usage rules:

- Cyan is the primary action and focus accent.
- Green represents success, not generic decoration.
- Yellow and red are reserved for meaningful operational statuses.
- Text contrast must remain readable.
- Status must never be communicated through color alone.

### 6.3 Typography

Preferred font:

- Inter for the primary interface.
- System sans-serif as fallback.

Typography hierarchy:

- Page title: 24–30px.
- Section heading: 18–22px.
- Card title: 14–16px.
- Body text: 14–16px.
- Supporting text: 12–13px.

Use consistent font weights and line heights.

Avoid excessive font size variation.

### 6.4 Spacing

Use a consistent spacing scale based on 4px increments.

Suggested scale:

- 4px: minimal spacing.
- 8px: compact spacing.
- 12px: small spacing.
- 16px: standard spacing.
- 24px: section spacing.
- 32px: large section spacing.
- 48px: major layout spacing.

### 6.5 Radius and Elevation

Suggested radius:

- Small controls: 6px.
- Inputs and buttons: 8px.
- Cards: 10–12px.
- Large panels: 14–16px.

Use subtle borders and shadows.

Do not rely on shadows alone to distinguish interactive elements.

---

## 7. Component Design Standards

All modules should reuse consistent UI components.

Required component categories:

### Navigation
- Sidebar.
- Topbar.
- Breadcrumbs.
- Navigation item.
- Mobile navigation drawer.

### Data Display
- KPI card.
- Data table.
- Status badge.
- Priority indicator.
- Avatar.
- Tooltip.
- Pagination.

### Forms
- Text input.
- Textarea.
- Select.
- Checkbox.
- Radio.
- Date picker.
- File upload.
- Validation message.

### Feedback
- Toast notification.
- Alert.
- Confirmation dialog.
- Loading skeleton.
- Empty state.
- Error state.

### AI Interface
- Chat message.
- Message composer.
- Code block.
- Source citation.
- Tool execution indicator.
- Approval dialog.

Use shadcn/ui where appropriate, with a consistent NEXORA theme.

Avoid implementing duplicate components with slightly different behavior.

---

## 8. Interaction and Motion

Animations should be subtle and purposeful.

Suggested motion:

- Sidebar transition: 180–220ms.
- Button hover: 120–160ms.
- Modal transition: 160–200ms.
- Page content transition: 180–240ms.
- Loading indicators: smooth and restrained.

Interaction principles:

- Buttons must have visible hover and focus states.
- Disabled controls must look clearly disabled.
- Destructive actions require confirmation.
- Loading states must prevent accidental duplicate submissions.
- Long-running AI tasks must communicate progress.
- Respect reduced-motion preferences.

Avoid excessive bounce, flashing, or continuous animation.

---

## 9. Responsive Design

Desktop-first design is preferred because NEXORA is an operational dashboard.

However, all important workflows must remain usable on smaller screens.

### Desktop
- Full hybrid layout.
- Expanded sidebar.
- Multi-column dashboards.
- Full data tables where practical.

### Tablet
- Collapsible sidebar.
- Reduced dashboard columns.
- Adaptive content widths.

### Mobile
- Drawer navigation.
- Single-column content.
- Responsive forms.
- Compact KPI cards.
- Horizontally scrollable tables when necessary.
- Touch-friendly interactive elements.

Responsive behavior must preserve usability rather than simply shrink desktop layouts.

---

## 10. Accessibility

Follow practical WCAG 2.2 AA principles where applicable.

Requirements:

- Sufficient color contrast.
- Keyboard-accessible navigation.
- Visible focus indicators.
- Semantic HTML.
- Accessible labels for form controls.
- Clear validation messages.
- Screen-reader-friendly status information.
- No color-only status communication.
- Reduced-motion support.

---

## 11. AI Experience and Trust

AI is a core product capability, but user trust must remain central.

Requirements:

- Clearly identify AI-generated content.
- Display supporting citations where available.
- Distinguish recommendations from executed actions.
- Show tool execution states.
- Require approval for sensitive actions.
- Explain failures without exposing internal secrets.
- Respect user and document permissions.
- Provide clear feedback when an answer is uncertain or unsupported.

AI must never bypass normal backend authorization.

---

## 12. Security and Privacy in UI/UX

Security must be reflected in interface behavior.

- Hide unauthorized navigation items.
- Never rely on hidden UI as the only access control.
- Do not display secrets in application interfaces.
- Confirm destructive operations.
- Protect sensitive document previews.
- Display only data the authenticated user is authorized to access.
- Avoid exposing internal stack traces.
- Provide clear session-expiration handling.
- Use secure authentication and token storage practices.

Backend authorization remains authoritative.

---

## 13. Design Implementation Rules

Frontend implementation must follow the confirmed stack:

- React.
- TypeScript.
- Vite.
- Tailwind CSS.
- shadcn/ui.
- TanStack Query.

Implementation guidelines:

1. Use reusable components.
2. Separate page composition from reusable UI elements.
3. Keep API state management separate from local UI state.
4. Use consistent design tokens.
5. Avoid unnecessary dependencies.
6. Use semantic and accessible components.
7. Keep responsive behavior predictable.
8. Avoid duplicating styling logic.
9. Validate forms consistently.
10. Provide loading, empty, success, and error states.

Do not introduce a new frontend framework or design system without explicit approval.

---

## 14. MVP Design Priorities

Implementation should follow the project roadmap.

### Priority 1 — Foundation
- Application shell.
- Sidebar.
- Topbar.
- Login page.
- Basic dashboard structure.
- Design tokens.

### Priority 2 — Core ITSM
- Ticket listing.
- Ticket details.
- Ticket creation.
- Ticket assignment.
- Asset listing and details.

### Priority 3 — Knowledge
- Knowledge listing.
- Article detail.
- Search experience.

### Priority 4 — AI
- AI Assistant interface.
- Conversation history.
- Source citations.
- Tool approval experience.

### Priority 5 — Advanced Operations
- RAG document interface.
- Analytics.
- Administrative screens.
- Advanced reporting.

Do not build advanced AI interfaces before the underlying core ITSM workflows are stable.

---

## 15. Design Acceptance Criteria

A feature is not considered design-complete until:

- It follows the NEXORA visual identity.
- It uses consistent design tokens.
- It is responsive.
- It provides loading, empty, and error states where applicable.
- Interactive elements have visible feedback.
- Forms provide clear validation.
- Accessibility has been considered.
- Permission-aware UI behavior is implemented.
- Sensitive actions have appropriate confirmation.
- The implementation does not compromise security.

---

## 16. Design Governance

This document is the initial design baseline for NEXORA.

Any major change to:
- Primary visual direction.
- Color system.
- Navigation structure.
- Main interaction patterns.
- Core user workflows.

Must be reviewed before implementation.

Small refinements may be made during development when they improve usability and consistency without changing the agreed direction.

The design specification must evolve alongside the product, while remaining consistent with `AGENTS.md`, `ARCHITECTURE.md`, and the project roadmap.

---

**Final Design Principle**

NEXORA should look and feel like a credible enterprise IT Operations platform: elegant, focused, intelligent, secure, and practical.

The interface must support real operational work first, with AI serving as a trustworthy enhancement rather than a visual gimmick.

NEXORA Anti-Generic UI Rules
1. Jangan menghasilkan layout dashboard SaaS generik.
2. Jangan menggunakan gradient sebagai dekorasi default.
3. Jangan membungkus semua elemen dalam rounded cards.
4. Jangan menambahkan grafik, badge, ikon, atau statistik tanpa tujuan.
5. Jangan menggunakan emoji sebagai ikon UI.
6. Jangan memakai font dan warna secara acak.
7. Jangan meniru template dashboard populer secara langsung.
8. Setiap halaman harus punya hierarki visual dan kebutuhan pengguna yang jelas.
9. Gunakan data nyata dari aplikasi, bukan angka palsu untuk mempercantik dashboard.
10. Prioritaskan konsistensi, detail interaksi, dan kualitas implementasi daripada efek visual.