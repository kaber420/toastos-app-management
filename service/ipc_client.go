package service

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/IceWhaleTech/CasaOS-Common/external"
)

const (
	defaultCoreIPCSocket         = "/run/toastnms/core.sock"
	defaultLocalStorageIPCSocket = "/run/toastnms/local-storage.sock"
)

func resolveSocketPath(explicit, envKey, fallback string) string {
	if explicit != "" {
		return explicit
	}
	if env := os.Getenv(envKey); env != "" {
		return env
	}
	return fallback
}

func newUnixHTTPClient(socketPath string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: timeout}).DialContext(ctx, "unix", socketPath)
			},
		},
	}
}

func newLocalStorageUnixClient(timeout time.Duration) *http.Client {
	sock := resolveSocketPath("", "TOASTNMS_LOCAL_STORAGE_SOCK", defaultLocalStorageIPCSocket)
	return newUnixHTTPClient(sock, timeout)
}

type unixNotifyService struct {
	socketPath string
	client     *http.Client
}

// NewUnixNotifyService sends host notifications to core-service over a Unix domain socket.
func NewUnixNotifyService(socketPath string) external.NotifyService {
	resolved := resolveSocketPath(socketPath, "TOASTNMS_CORE_SOCK", defaultCoreIPCSocket)
	return &unixNotifyService{
		socketPath: resolved,
		client:     newUnixHTTPClient(resolved, 5*time.Second),
	}
}

func (n *unixNotifyService) SendNotify(path string, message interface{}) error {
	body, err := stdjson.Marshal(message)
	if err != nil {
		return err
	}
	target := "http://unix/v1/notify/" + strings.TrimPrefix(path, "/")
	resp, err := n.client.Post(target, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errors.New("failed to send notify (status code: " + fmt.Sprint(resp.StatusCode) + ")")
	}
	return nil
}

func (n *unixNotifyService) SendSystemStatusNotify(message map[string]interface{}) error {
	return n.SendNotify("system_status", message)
}
