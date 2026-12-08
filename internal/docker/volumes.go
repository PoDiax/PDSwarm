package docker

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/volume"
)

const volumeDiskUsageTTL = 45 * time.Second

var (
	ErrVolumeNameRequired = errors.New("volume name is required")
)

// ListVolumes returns the volumes configured in the docker host without blocking on DiskUsage.
// Cached size & refcount data from Docker's DiskUsage API is applied when available and
// refreshed asynchronously in the background with singleflight deduplication.
func (s *Service) ListVolumes(ctx context.Context) (volume.ListResponse, error) {
	if s == nil || s.cli == nil {
		return volume.ListResponse{}, errors.New("docker service not available")
	}

	resp, err := s.cli.VolumeList(ctx, volume.ListOptions{})
	if err != nil {
		return volume.ListResponse{}, err
	}

	var cachedUsage map[string]*volume.UsageData
	shouldRefresh := false

	s.volUsageMu.Lock()
	if len(s.volUsageMap) > 0 {
		cachedUsage = s.volUsageMap
	}
	if time.Now().After(s.volUsageExp) && !s.volUsageRefreshing {
		s.volUsageRefreshing = true
		shouldRefresh = true
	}
	s.volUsageMu.Unlock()

	if len(cachedUsage) > 0 {
		for _, v := range resp.Volumes {
			if v != nil {
				if ud, ok := cachedUsage[v.Name]; ok {
					udCopy := *ud
					v.UsageData = &udCopy
				}
			}
		}
	}

	if shouldRefresh {
		go s.refreshVolumeDiskUsage()
	}

	return resp, nil
}

func (s *Service) refreshVolumeDiskUsage() {
	defer func() {
		s.volUsageMu.Lock()
		s.volUsageRefreshing = false
		s.volUsageMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	du, duErr := s.cli.DiskUsage(ctx, types.DiskUsageOptions{
		Types: []types.DiskUsageObject{types.VolumeObject},
	})
	if duErr != nil {
		du, duErr = s.cli.DiskUsage(ctx, types.DiskUsageOptions{})
	}
	if duErr != nil {
		// Back off briefly before retrying on error
		s.volUsageMu.Lock()
		s.volUsageExp = time.Now().Add(10 * time.Second)
		s.volUsageMu.Unlock()
		return
	}

	usageMap := make(map[string]*volume.UsageData, len(du.Volumes))
	for _, v := range du.Volumes {
		if v != nil && v.UsageData != nil {
			udCopy := *v.UsageData
			usageMap[v.Name] = &udCopy
		}
	}

	s.volUsageMu.Lock()
	s.volUsageMap = usageMap
	s.volUsageExp = time.Now().Add(volumeDiskUsageTTL)
	s.volUsageMu.Unlock()
}

// CreateVolume creates a volume in the docker host.
func (s *Service) CreateVolume(ctx context.Context, name string, labels map[string]string) (volume.Volume, error) {
	if strings.TrimSpace(name) == "" {
		return volume.Volume{}, ErrVolumeNameRequired
	}
	return s.cli.VolumeCreate(ctx, volume.CreateOptions{
		Name:   name,
		Labels: labels,
	})
}

// RemoveVolume removes a volume from the docker host.
func (s *Service) RemoveVolume(ctx context.Context, name string, force bool) error {
	if strings.TrimSpace(name) == "" {
		return ErrVolumeNameRequired
	}
	return s.cli.VolumeRemove(ctx, name, force)
}

// PruneVolumes deletes unused volumes from the docker host.
func (s *Service) PruneVolumes(ctx context.Context) (volume.PruneReport, error) {
	return s.cli.VolumesPrune(ctx, filters.NewArgs())
}
