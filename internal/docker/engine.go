package docker

import (
	"context"
	"strings"

	"github.com/docker/docker/api/types/system"
)

// EngineInfo holds metadata about the underlying container engine (Docker or Podman).
type EngineInfo struct {
	Type          string `json:"type"`           // "docker" or "podman"
	DisplayName   string `json:"display_name"`   // "Docker Engine" or "Podman"
	Version       string `json:"version"`        // e.g. "29.9.1" or "5.0.3"
	ServerVersion string `json:"server_version"` // e.g. "Docker Engine 29.9.1" or "Podman 5.0.3"
}

// GetEngineInfo interrogates the daemon and returns whether it is Docker or Podman.
// Results are cached per Service instance once successfully retrieved from the daemon.
func (s *Service) GetEngineInfo(ctx context.Context) EngineInfo {
	return s.GetEngineInfoFromSystemInfo(ctx, nil)
}

// GetEngineInfoFromSystemInfo returns cached engine metadata or resolves it using the
// provided system.Info (avoiding a duplicate /info daemon call when already fetched).
func (s *Service) GetEngineInfoFromSystemInfo(ctx context.Context, sysInfo *system.Info) EngineInfo {
	if s != nil {
		s.engineInfoMu.RLock()
		cached := s.engineInfo
		s.engineInfoMu.RUnlock()
		if cached != nil {
			return *cached
		}
	}

	engineType := "docker"
	displayName := "Docker Engine"
	version := ""
	serverVersion := ""

	// Check daemon host string for "podman"
	if s != nil && s.cli != nil {
		hostStr := strings.ToLower(s.cli.DaemonHost())
		if strings.Contains(hostStr, "podman") {
			engineType = "podman"
			displayName = "Podman"
		}
	}

	gotDaemonData := false

	// 1. Inspect ServerVersion if available
	if s != nil && s.cli != nil {
		ver, err := s.cli.ServerVersion(ctx)
		if err == nil {
			gotDaemonData = true
			if ver.Version != "" {
				version = ver.Version
				serverVersion = ver.Version
			}

			// Check Platform Name
			if strings.Contains(strings.ToLower(ver.Platform.Name), "podman") {
				engineType = "podman"
				displayName = "Podman"
			}

			// Check Components
			for _, comp := range ver.Components {
				cName := strings.ToLower(comp.Name)
				if strings.Contains(cName, "podman") {
					engineType = "podman"
					displayName = "Podman"
					if comp.Version != "" {
						version = comp.Version
					}
					break
				}
			}
		}
	}

	// 2. Inspect System Info for additional clues (reuse caller-provided info if available)
	var info system.Info
	var infoErr error
	if sysInfo != nil {
		info = *sysInfo
		gotDaemonData = true
	} else if s != nil && s.cli != nil {
		info, infoErr = s.cli.Info(ctx)
		if infoErr == nil {
			gotDaemonData = true
		}
	}

	if sysInfo != nil || infoErr == nil {
		if version == "" {
			version = info.ServerVersion
		}
		if serverVersion == "" {
			serverVersion = info.ServerVersion
		}

		svLower := strings.ToLower(info.ServerVersion)
		if strings.Contains(svLower, "podman") {
			engineType = "podman"
			displayName = "Podman"
		}

		if strings.Contains(strings.ToLower(info.InitBinary), "podman") ||
			strings.Contains(strings.ToLower(info.Name), "podman") {
			engineType = "podman"
			displayName = "Podman"
		}
	}

	// Clean up and format ServerVersion string
	if engineType == "podman" {
		if !strings.HasPrefix(strings.ToLower(serverVersion), "podman") {
			if version != "" {
				serverVersion = "Podman " + version
			} else {
				serverVersion = "Podman"
			}
		}
	} else {
		if !strings.HasPrefix(strings.ToLower(serverVersion), "docker") {
			if version != "" {
				serverVersion = "Docker Engine " + version
			} else {
				serverVersion = "Docker Engine"
			}
		}
	}

	res := EngineInfo{
		Type:          engineType,
		DisplayName:   displayName,
		Version:       version,
		ServerVersion: serverVersion,
	}

	if s != nil && gotDaemonData {
		s.engineInfoMu.Lock()
		if s.engineInfo == nil {
			copyRes := res
			s.engineInfo = &copyRes
		}
		s.engineInfoMu.Unlock()
	}

	return res
}
