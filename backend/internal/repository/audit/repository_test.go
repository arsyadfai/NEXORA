package audit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"nexora/backend/internal/service/authentication"
)

type fakeExecutor struct {
	query string
	args  []any
	err   error
}

func (f *fakeExecutor) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	f.query = query
	f.args = args
	return nil, f.err
}

func validEvent() Event {
	id := uint64(9)
	return Event{ActorUserID: &id, RequestID: "req-123", Action: "ticket.status_changed", TargetType: "ticket", TargetPublicID: "550e8400-e29b-41d4-a716-446655440000", Outcome: "success", SourceIP: net.ParseIP("192.0.2.1"), UserAgent: "NEXORA test client", Metadata: map[string]any{"changed_fields": []string{"status"}, "status_from": "open", "status_to": "closed"}}
}

func TestEventValidationAndInsert(t *testing.T) {
	exec := &fakeExecutor{}
	if err := NewRepository(exec).Insert(context.Background(), validEvent()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exec.query, "INSERT INTO audit_logs") || len(exec.args) != 9 {
		t.Fatalf("unexpected insert statement/args: %q %d", exec.query, len(exec.args))
	}
	if got, ok := exec.args[6].([]byte); !ok || net.IP(got).String() != "192.0.2.1" || len(got) != net.IPv6len {
		t.Fatalf("source IP argument = %#v", exec.args[6])
	}
	if got := exec.args[7]; got != "NEXORA test client" {
		t.Fatalf("user agent argument = %#v", got)
	}
}

func TestSessionAuditAdapterMapsPublicTargetAndAllowsMissingTarget(t *testing.T) {
	publicID := "550e8400-e29b-41d4-a716-446655440000"
	event := authentication.SessionAuditEvent{
		Action: authentication.AuditActionSessionRotated, Outcome: authentication.AuditOutcomeSuccess,
		TargetSessionID: publicID,
	}
	mapped, err := sessionAuditEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	if mapped.TargetType != "session" || mapped.TargetPublicID != publicID {
		t.Fatalf("mapped target = (%q, %q)", mapped.TargetType, mapped.TargetPublicID)
	}
	if err := mapped.Validate(); err != nil {
		t.Fatalf("mapped event is invalid: %v", err)
	}
	exec := &fakeExecutor{}
	if err := NewRepository(exec).Insert(context.Background(), mapped); err != nil {
		t.Fatal(err)
	}
	if exec.args[3] != "session" || exec.args[4] != publicID {
		t.Fatalf("stored target args = (%#v, %#v)", exec.args[3], exec.args[4])
	}

	event.TargetSessionID = ""
	mapped, err = sessionAuditEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	if mapped.TargetType != "" || mapped.TargetPublicID != "" {
		t.Fatalf("missing target changed behavior: (%q, %q)", mapped.TargetType, mapped.TargetPublicID)
	}
}

func TestSessionAuditAdapterAllowsLifecycleReasonsAndRejectsUnknownAction(t *testing.T) {
	for _, tc := range []struct{ action, outcome, reason string }{
		{authentication.AuditActionSessionReuseDetected, authentication.AuditOutcomeSuccess, authentication.AuditReasonTokenReuse},
		{authentication.AuditActionSessionValidationFailed, authentication.AuditOutcomeFailure, authentication.AuditReasonIdleExpired},
		{authentication.AuditActionSessionValidationFailed, authentication.AuditOutcomeFailure, authentication.AuditReasonAbsoluteExpired},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			mapped, err := sessionAuditEvent(authentication.SessionAuditEvent{
				Action: tc.action, Outcome: tc.outcome, ReasonCode: tc.reason,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := mapped.Validate(); err != nil {
				t.Fatalf("lifecycle reason rejected: %v", err)
			}
		})
	}
	if _, err := sessionAuditEvent(authentication.SessionAuditEvent{
		Action: "auth.session.arbitrary", Outcome: authentication.AuditOutcomeSuccess,
	}); err == nil {
		t.Fatal("unknown session action accepted")
	}
}

func TestEventRejectsInvalidFields(t *testing.T) {
	base := validEvent()
	tests := map[string]func(*Event){
		"missing action":      func(e *Event) { e.Action = "" },
		"action too long":     func(e *Event) { e.Action = strings.Repeat("a", 81) },
		"request ID too long": func(e *Event) { e.RequestID = strings.Repeat("a", 129) },
		"invalid outcome":     func(e *Event) { e.Outcome = "unknown" },
		"invalid IP":          func(e *Event) { e.SourceIP = net.IP{1, 2, 3} },
		"user agent too long": func(e *Event) { e.UserAgent = strings.Repeat("a", 513) },
		"invalid UUID":        func(e *Event) { e.TargetPublicID = "not-a-uuid" },
		"unpaired target":     func(e *Event) { e.TargetType = "" },
		"zero actor":          func(e *Event) { zero := uint64(0); e.ActorUserID = &zero },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			event := base
			event.Metadata = map[string]any{}
			mutate(&event)
			if err := event.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestMetadataRejectsUnallowlistedSensitiveAndUnsafeValues(t *testing.T) {
	for name, metadata := range map[string]map[string]any{
		"unlisted key":         {"comment": "hello"},
		"password key":         {"password": "example"},
		"token like value":     {"reason_code": "bearer-token"},
		"free form value":      {"status_to": "user supplied text"},
		"wrong type":           {"status_to": 42},
		"unknown field":        {"changed_fields": []string{"email"}},
		"unknown reason":       {"reason_code": "something_else"},
		"unknown status":       {"status_from": "waiting"},
		"unknown role":         {"role_code": "superadmin"},
		"empty scalar":         {"reason_code": ""},
		"too long scalar":      {"role_code": strings.Repeat("a", 65)},
		"empty field list":     {"changed_fields": []string{}},
		"too many field items": {"changed_fields": make([]string, 21)},
		"wrong field list":     {"changed_fields": []any{"status"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := validEvent()
			e.Metadata = metadata
			if err := e.Validate(); err == nil {
				t.Fatal("expected metadata validation error")
			}
		})
	}
}

func TestMetadataAcceptsPerFieldAllowlistedValues(t *testing.T) {
	validMetadata := []map[string]any{
		{"changed_fields": []string{"status", "priority", "assignee_id"}},
		{"reason_code": "user_requested"},
		{"reason_code": "policy_violation"},
		{"status_from": "waiting_for_requester", "status_to": "resolved"},
		{"role_code": "administrator"},
		{"role_code": "agent"},
		{"role_code": "requester"},
	}
	for i, metadata := range validMetadata {
		t.Run(fmt.Sprintf("case_%d", i), func(t *testing.T) {
			e := validEvent()
			e.Metadata = metadata
			if err := e.Validate(); err != nil {
				t.Fatalf("valid metadata rejected: %v", err)
			}
		})
	}
}

func TestInsertReturnsExecutorError(t *testing.T) {
	want := errors.New("write failed")
	exec := &fakeExecutor{err: want}
	if err := NewRepository(exec).Insert(context.Background(), validEvent()); !errors.Is(err, want) {
		t.Fatalf("Insert error = %v", err)
	}
}
