package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"snmpdesk/internal/jobs"
	"snmpdesk/internal/snmp"
)

type testExecutor struct{}

func (testExecutor) Execute(_ context.Context, target snmp.Target, request snmp.Request) []snmp.Result {
	return []snmp.Result{{Target: target.Host, Operation: request.Operation, OID: request.OIDs[0], Status: "success"}}
}

func TestAPIRequiresBearerTokenWhenConfigured(t *testing.T) {
	handler := NewHandler(jobs.NewManager(testExecutor{}), "local-test-token", nil)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthorized.Code)
	}

	authorizedRequest := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	authorizedRequest.Header.Set("Authorization", "Bearer local-test-token")
	authorized := httptest.NewRecorder()
	handler.ServeHTTP(authorized, authorizedRequest)
	if authorized.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", authorized.Code)
	}
}

func TestStartJobRejectsUnknownFields(t *testing.T) {
	handler := NewHandler(jobs.NewManager(testExecutor{}), "", nil)
	request := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{"targets":[],"oids":[],"unexpected":"secret"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", response.Code, response.Body.String())
	}
}

func TestUnknownAPIPathDoesNotReturnSPA(t *testing.T) {
	handler := NewHandler(jobs.NewManager(testExecutor{}), "", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/missing", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", response.Code)
	}
	if strings.Contains(response.Header().Get("Content-Type"), "text/html") {
		t.Fatal("unknown API endpoint returned HTML")
	}
}
