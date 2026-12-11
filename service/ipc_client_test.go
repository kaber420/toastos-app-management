package service

import (
	stdjson "encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
)

func TestUnixNotifyService_SendsJSONOverUnixSocket(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "core.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer ln.Close()

	var gotPath string
	var gotPayload map[string]interface{}
	done := make(chan struct{})

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_ = stdjson.NewDecoder(r.Body).Decode(&gotPayload)
			w.WriteHeader(http.StatusOK)
			close(done)
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	svc := NewUnixNotifyService(sockPath)
	if err := svc.SendSystemStatusNotify(map[string]interface{}{"ok": true}); err != nil {
		t.Fatalf("SendSystemStatusNotify failed: %v", err)
	}
	<-done

	if gotPath != "/v1/notify/system_status" {
		t.Fatalf("expected path /v1/notify/system_status, got %s", gotPath)
	}
	if gotPayload["ok"] != true {
		t.Fatalf("expected payload ok=true, got %#v", gotPayload)
	}
}
