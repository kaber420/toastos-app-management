// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 kaber420

package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/IceWhaleTech/CasaOS-AppManagement/pkg/config"
	"github.com/IceWhaleTech/CasaOS-Common/utils/logger"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/docker/client"
	"go.uber.org/zap"
)

// ContainerMountStatus combines Docker container mount metadata with host inspection.
type ContainerMountStatus struct {
	AppName       string `json:"app_name"`
	ContainerID   string `json:"container_id"`
	ContainerName string `json:"container_name"`
	Source        string `json:"source"`
	Target        string `json:"target"`
	ReadOnly      bool   `json:"read_only"`
	Exists        bool   `json:"exists"`
	Device        string `json:"device"`
	MountPoint    string `json:"mount_point"`
	FSType        string `json:"fs_type"`
	IsPOSIX       bool   `json:"is_posix"`
	OnRootFS      bool   `json:"on_root_fs"`
	Size          uint64 `json:"size"`
	Avail         uint64 `json:"avail"`
	OwnerUID      int    `json:"owner_uid"`
	OwnerGID      int    `json:"owner_gid"`
	Mode          string `json:"mode"`
	TargetUID     int    `json:"target_uid"`
	TargetGID     int    `json:"target_gid"`
	Status        string `json:"status"`
	CanFix        bool   `json:"can_fix"`
	Message       string `json:"message,omitempty"`
}

type localStorageInspectItem struct {
	Path      string `json:"path"`
	TargetUID int    `json:"target_uid"`
	TargetGID int    `json:"target_gid"`
	ReadOnly  bool   `json:"read_only"`
}

type localStorageInspectResult struct {
	Path       string `json:"path"`
	Exists     bool   `json:"exists"`
	Device     string `json:"device"`
	MountPoint string `json:"mount_point"`
	FSType     string `json:"fs_type"`
	IsPOSIX    bool   `json:"is_posix"`
	OnRootFS   bool   `json:"on_root_fs"`
	Size       uint64 `json:"size"`
	Avail      uint64 `json:"avail"`
	OwnerUID   int    `json:"owner_uid"`
	OwnerGID   int    `json:"owner_gid"`
	Mode       string `json:"mode"`
	TargetUID  int    `json:"target_uid"`
	TargetGID  int    `json:"target_gid"`
	ReadOnly   bool   `json:"read_only"`
	Status     string `json:"status"`
	CanFix     bool   `json:"can_fix"`
	Message    string `json:"message,omitempty"`
}

func parseUIDGIDString(userStr string) (int, int, bool) {
	userStr = strings.TrimSpace(userStr)
	if userStr == "" {
		return -1, -1, false
	}
	parts := strings.SplitN(userStr, ":", 2)
	uid, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || uid < 0 {
		return -1, -1, false
	}
	gid := uid
	if len(parts) == 2 {
		g, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || g < 0 {
			return -1, -1, false
		}
		gid = g
	}
	return uid, gid, true
}

func parseUIDGIDPair(userStr string, env map[string]*string) (int, int, bool) {
	if uid, gid, ok := parseUIDGIDString(userStr); ok {
		return uid, gid, true
	}
	if env == nil {
		return -1, -1, false
	}
	var puid, pgid string
	if v := env["PUID"]; v != nil {
		puid = strings.TrimSpace(*v)
	}
	if v := env["PGID"]; v != nil {
		pgid = strings.TrimSpace(*v)
	}
	if puid == "" {
		return -1, -1, false
	}
	uid, err := strconv.Atoi(puid)
	if err != nil || uid < 0 {
		return -1, -1, false
	}
	gid := uid
	if pgid != "" {
		if g, err := strconv.Atoi(pgid); err == nil && g >= 0 {
			gid = g
		}
	}
	return uid, gid, true
}

func parseUIDGIDFromEnvSlice(userStr string, envSlice []string) (int, int, bool) {
	if uid, gid, ok := parseUIDGIDString(userStr); ok {
		return uid, gid, true
	}
	envMap := make(map[string]*string, 2)
	for _, entry := range envSlice {
		if strings.HasPrefix(entry, "PUID=") {
			val := strings.TrimPrefix(entry, "PUID=")
			envMap["PUID"] = &val
		} else if strings.HasPrefix(entry, "PGID=") {
			val := strings.TrimPrefix(entry, "PGID=")
			envMap["PGID"] = &val
		}
	}
	return parseUIDGIDPair("", envMap)
}

func resolveLocalStorageBaseURL() string {
	routesPath := filepath.Join(config.CommonInfo.RuntimePath, "routes.json")
	data, err := os.ReadFile(routesPath)
	if err == nil {
		var routes map[string]string
		if json.Unmarshal(data, &routes) == nil {
			if target, ok := routes["/v1/storage"]; ok && target != "" {
				return strings.TrimRight(target, "/")
			}
		}
	}
	return "http://127.0.0.1"
}

// PrepareBindMountViaLocalStorage asks local-storage to prepare a new bind mount
// directory with target uid/gid ownership before container start.
func PrepareBindMountViaLocalStorage(path string, uid, gid int, readOnly bool) error {
	if readOnly || strings.TrimSpace(path) == "" {
		return nil
	}

	payload := map[string]interface{}{
		"path":       path,
		"target_uid": uid,
		"target_gid": gid,
		"read_only":  readOnly,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	baseURL := resolveLocalStorageBaseURL()
	httpClient := &http.Client{Timeout: 3 * time.Second}
	resp, err := httpClient.Post(baseURL+"/v1/storage/mounts/prepare", "application/json", bytes.NewReader(body))
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}
		logger.Info("local-storage prepare mount returned non-200, falling back", zap.Int("status", resp.StatusCode), zap.String("path", path))
	} else {
		logger.Info("local-storage prepare mount unreachable, falling back", zap.Error(err), zap.String("path", path))
	}

	// Safe fallback only when the directory does not exist yet.
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		if uid >= 0 && gid >= 0 {
			return os.Chown(path, uid, gid)
		}
	}
	return nil
}

// ListContainerMountsWithPermissions inspects bind mounts for all Docker containers
// using local-storage's mount inspector.
func ListContainerMountsWithPermissions(ctx context.Context) ([]ContainerMountStatus, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, err
	}
	defer cli.Close()

	containers, err := cli.ContainerList(ctx, types.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}

	type rawMount struct {
		appName       string
		containerID   string
		containerName string
		source        string
		target        string
		readOnly      bool
		targetUID     int
		targetGID     int
	}

	var collected []rawMount
	var inspectItems []localStorageInspectItem

	for _, c := range containers {
		info, err := cli.ContainerInspect(ctx, c.ID)
		if err != nil {
			continue
		}

		cName := strings.TrimPrefix(info.Name, "/")
		appName := cName
		if info.Config != nil && info.Config.Labels != nil {
			if proj := info.Config.Labels["com.docker.compose.project"]; proj != "" {
				appName = proj
			}
		}

		uid, gid := -1, -1
		if info.Config != nil {
			if u, g, ok := parseUIDGIDFromEnvSlice(info.Config.User, info.Config.Env); ok {
				uid, gid = u, g
			}
		}

		for _, m := range info.Mounts {
			if m.Type != mount.TypeBind {
				continue
			}
			ro := !m.RW
			collected = append(collected, rawMount{
				appName:       appName,
				containerID:   c.ID,
				containerName: cName,
				source:        m.Source,
				target:        m.Destination,
				readOnly:      ro,
				targetUID:     uid,
				targetGID:     gid,
			})
			inspectItems = append(inspectItems, localStorageInspectItem{
				Path:      m.Source,
				TargetUID: uid,
				TargetGID: gid,
				ReadOnly:  ro,
			})
		}
	}

	if len(collected) == 0 {
		return []ContainerMountStatus{}, nil
	}

	reqBody, err := json.Marshal(map[string]interface{}{"items": inspectItems})
	if err != nil {
		return nil, err
	}

	baseURL := resolveLocalStorageBaseURL()
	httpClient := &http.Client{Timeout: 5 * time.Second}
	resp, err := httpClient.Post(baseURL+"/v1/storage/mounts/inspect", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to inspect mounts via local-storage: %w", err)
	}
	defer resp.Body.Close()

	var apiResp struct {
		Success int                         `json:"success"`
		Message string                      `json:"message"`
		Data    []localStorageInspectResult `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, err
	}

	out := make([]ContainerMountStatus, 0, len(collected))
	for i, rm := range collected {
		entry := ContainerMountStatus{
			AppName:       rm.appName,
			ContainerID:   rm.containerID,
			ContainerName: rm.containerName,
			Source:        rm.source,
			Target:        rm.target,
			ReadOnly:      rm.readOnly,
			TargetUID:     rm.targetUID,
			TargetGID:     rm.targetGID,
			OwnerUID:      -1,
			OwnerGID:      -1,
			IsPOSIX:       true,
			Status:        "OK",
		}
		if i < len(apiResp.Data) {
			ins := apiResp.Data[i]
			entry.Exists = ins.Exists
			entry.Device = ins.Device
			entry.MountPoint = ins.MountPoint
			entry.FSType = ins.FSType
			entry.IsPOSIX = ins.IsPOSIX
			entry.OnRootFS = ins.OnRootFS
			entry.Size = ins.Size
			entry.Avail = ins.Avail
			entry.OwnerUID = ins.OwnerUID
			entry.OwnerGID = ins.OwnerGID
			entry.Mode = ins.Mode
			entry.Status = ins.Status
			entry.CanFix = ins.CanFix
			entry.Message = ins.Message
		}
		out = append(out, entry)
	}
	return out, nil
}
