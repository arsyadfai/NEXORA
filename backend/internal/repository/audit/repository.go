package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
	"unicode"

	"nexora/backend/internal/service/authentication"
)

// Executor is the minimal SQL surface required by Insert; *sql.Tx implements it.
type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type Event struct {
	ActorUserID    *uint64
	RequestID      string
	Action         string
	TargetType     string
	TargetPublicID string
	Outcome        string
	SourceIP       net.IP
	UserAgent      string
	Metadata       map[string]any
}

type Repository struct{ exec Executor }

func NewRepository(exec Executor) *Repository { return &Repository{exec: exec} }

// RecordLogin adapts the audit repository to the authentication service contract.
func (r *Repository) RecordLogin(ctx context.Context, tx *sql.Tx, event authentication.LoginAuditEvent) error {
	if tx == nil {
		return fmt.Errorf("audit transaction is required")
	}
	return NewRepository(tx).Insert(ctx, Event{
		ActorUserID: event.ActorUserID,
		Action:      "auth.login",
		Outcome:     event.Outcome,
	})
}

// RecordSession adapts session lifecycle audit events to the same transaction.
func (r *Repository) RecordSession(ctx context.Context, tx *sql.Tx, event authentication.SessionAuditEvent) error {
	if tx == nil {
		return fmt.Errorf("audit transaction is required")
	}
	auditEvent, err := sessionAuditEvent(event)
	if err != nil {
		return err
	}
	return NewRepository(tx).Insert(ctx, auditEvent)
}

func sessionAuditEvent(event authentication.SessionAuditEvent) (Event, error) {
	if !allowedSessionActions[event.Action] {
		return Event{}, fmt.Errorf("invalid session audit action")
	}
	var metadata map[string]any
	if event.ReasonCode != "" {
		metadata = map[string]any{"reason_code": event.ReasonCode}
	}
	result := Event{
		ActorUserID: event.ActorUserID,
		RequestID:   event.RequestID,
		Action:      event.Action,
		Outcome:     event.Outcome,
		SourceIP:    event.SourceIP,
		UserAgent:   event.UserAgent,
		Metadata:    metadata,
	}
	if event.TargetSessionID != "" {
		result.TargetType = "session"
		result.TargetPublicID = event.TargetSessionID
	}
	return result, nil
}

var codePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
var allowedMetadataKeys = map[string]bool{
	"changed_fields": true,
	"reason_code":    true,
	"status_from":    true,
	"status_to":      true,
	"role_code":      true,
}
var allowedChangedFields = map[string]bool{
	"status": true, "priority": true, "assignee_id": true, "requester_user_id": true,
	"category_id": true, "title": true, "description": true, "role_code": true,
	"account_status": true, "must_change_password": true,
}
var allowedReasonCodes = map[string]bool{
	"user_requested": true, "resolved": true, "duplicate": true,
	"policy_violation": true, "administrative_action": true,
	authentication.AuditReasonTokenReuse:      true,
	authentication.AuditReasonIdleExpired:     true,
	authentication.AuditReasonAbsoluteExpired: true,
}
var allowedSessionActions = map[string]bool{
	authentication.AuditActionSessionCreated:          true,
	authentication.AuditActionSessionRotated:          true,
	authentication.AuditActionSessionRevoked:          true,
	authentication.AuditActionSessionFamilyRevoked:    true,
	authentication.AuditActionSessionReuseDetected:    true,
	authentication.AuditActionSessionValidationFailed: true,
}
var allowedStatuses = map[string]bool{
	"open": true, "in_progress": true, "waiting_for_requester": true,
	"resolved": true, "closed": true,
}
var allowedRoleCodes = map[string]bool{
	"administrator": true, "agent": true, "requester": true,
}
var sensitiveMetadataKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|cookie|credential|authorization|request.?body|payload|api.?key)`)
var sensitiveMetadataValue = regexp.MustCompile(`(?i)(password|passwd|secret|token|cookie|credential|authorization|bearer|api.?key|eyJ[A-Za-z0-9_-]{10,})`)

func (e Event) Validate() error {
	if e.ActorUserID != nil && *e.ActorUserID == 0 {
		return fmt.Errorf("actor user ID must be positive")
	}
	if e.RequestID != "" && !validText(e.RequestID, 128, true) {
		return fmt.Errorf("invalid request ID")
	}
	if !validCode(e.Action, 80) {
		return fmt.Errorf("invalid audit action")
	}
	if e.TargetType != "" && !validCode(e.TargetType, 60) {
		return fmt.Errorf("invalid target type")
	}
	if e.TargetPublicID != "" && !uuidPattern.MatchString(e.TargetPublicID) {
		return fmt.Errorf("invalid target public ID")
	}
	if (e.TargetType == "") != (e.TargetPublicID == "") {
		return fmt.Errorf("target type and public ID must be provided together")
	}
	switch e.Outcome {
	case "success", "failure", "denied":
	default:
		return fmt.Errorf("invalid audit outcome")
	}
	if len(e.SourceIP) != 0 && e.SourceIP.To16() == nil {
		return fmt.Errorf("invalid source IP")
	}
	if e.UserAgent != "" && !validText(e.UserAgent, 512, false) {
		return fmt.Errorf("invalid user agent")
	}
	return validateMetadata(e.Metadata)
}

func (r *Repository) Insert(ctx context.Context, event Event) error {
	if r == nil || r.exec == nil {
		return fmt.Errorf("audit SQL executor is required")
	}
	if err := event.Validate(); err != nil {
		return err
	}
	var metadata any
	if len(event.Metadata) != 0 {
		encoded, err := json.Marshal(event.Metadata)
		if err != nil {
			return fmt.Errorf("encode audit metadata: %w", err)
		}
		metadata = string(encoded)
	}
	var actor any
	if event.ActorUserID != nil {
		actor = *event.ActorUserID
	}
	var requestID, targetType, publicID, sourceIP, userAgent any
	if event.RequestID != "" {
		requestID = event.RequestID
	}
	if event.TargetType != "" {
		targetType, publicID = event.TargetType, event.TargetPublicID
	}
	if len(event.SourceIP) != 0 {
		// Store both IPv4 and IPv6 in the column's canonical 16-byte form.
		sourceIP = []byte(event.SourceIP.To16())
	}
	if event.UserAgent != "" {
		userAgent = event.UserAgent
	}
	_, err := r.exec.ExecContext(ctx, `INSERT INTO audit_logs
		(actor_user_id, request_id, action, target_type, target_public_id, outcome, source_ip, user_agent, metadata_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, actor, requestID, event.Action, targetType, publicID, event.Outcome, sourceIP, userAgent, metadata)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func validCode(value string, max int) bool {
	return len(value) > 0 && len(value) <= max && codePattern.MatchString(value)
}

func validText(value string, max int, ascii bool) bool {
	if value == "" || len(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || (ascii && r > unicode.MaxASCII) {
			return false
		}
	}
	return true
}

func validateMetadata(metadata map[string]any) error {
	if len(metadata) > 10 {
		return fmt.Errorf("too many audit metadata fields")
	}
	for key, value := range metadata {
		if !allowedMetadataKeys[key] || sensitiveMetadataKey.MatchString(key) {
			return fmt.Errorf("audit metadata key is not allowed")
		}
		switch key {
		case "changed_fields":
			fields, ok := value.([]string)
			if !ok || len(fields) == 0 || len(fields) > 20 {
				return fmt.Errorf("invalid audit metadata value type or size")
			}
			for _, field := range fields {
				if !allowedChangedFields[field] || !validCode(field, 64) {
					return fmt.Errorf("invalid audit metadata value")
				}
			}
		case "reason_code", "status_from", "status_to", "role_code":
			code, ok := value.(string)
			if !ok {
				return fmt.Errorf("invalid audit metadata value type")
			}
			allowed := map[string]bool{}
			switch key {
			case "reason_code":
				allowed = allowedReasonCodes
			case "status_from", "status_to":
				allowed = allowedStatuses
			case "role_code":
				allowed = allowedRoleCodes
			}
			isTokenReuseReason := key == "reason_code" && code == authentication.AuditReasonTokenReuse
			if !validText(code, 64, true) || !codePattern.MatchString(code) || !allowed[code] || (sensitiveMetadataValue.MatchString(code) && !isTokenReuseReason) {
				return fmt.Errorf("invalid audit metadata value")
			}
		}
	}
	return nil
}
