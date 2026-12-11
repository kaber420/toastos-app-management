package route

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAppManagementTCPRequiresJWTWithoutLoopbackSkipper(t *testing.T) {
	v1 := InitV1Router()
	req1 := httptest.NewRequest(http.MethodGet, "/v1/container/usage", nil)
	req1.RemoteAddr = "127.0.0.1:43210"
	rec1 := httptest.NewRecorder()
	v1.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("v1 expected 401 Unauthorized on TCP loopback without JWT, got %d", rec1.Code)
	}

	v2 := InitV2Router()
	req2 := httptest.NewRequest(http.MethodGet, "/v2/app_management/compose/test", nil)
	req2.RemoteAddr = "127.0.0.1:43210"
	rec2 := httptest.NewRecorder()
	v2.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("v2 expected 401 Unauthorized on TCP loopback without JWT, got %d", rec2.Code)
	}
}
