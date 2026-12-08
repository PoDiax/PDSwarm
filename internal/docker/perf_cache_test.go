package docker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/podiax/pdswarm/internal/docker"
)

func newMockDockerService(t *testing.T, handler http.HandlerFunc) (*docker.Service, func()) {
	t.Helper()
	srv := httptest.NewServer(handler)
	cli, err := client.NewClientWithOpts(
		client.WithHost(srv.URL),
		client.WithVersion("1.47"),
	)
	if err != nil {
		srv.Close()
		t.Fatalf("failed to create mock docker client: %v", err)
	}
	svc := docker.NewServiceWithClient(cli)
	return svc, func() {
		_ = svc.Close()
		srv.Close()
	}
}

func TestSystemInfoAndEngineInfoCaching(t *testing.T) {
	var infoCalls atomic.Int32
	var versionCalls atomic.Int32

	svc, cleanup := newMockDockerService(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/info"):
			infoCalls.Add(1)
			_ = json.NewEncoder(w).Encode(system.Info{
				ServerVersion: "27.5.1",
				NCPU:          8,
				MemTotal:      16 * 1024 * 1024 * 1024,
			})
		case strings.HasSuffix(r.URL.Path, "/version"):
			versionCalls.Add(1)
			_ = json.NewEncoder(w).Encode(types.Version{
				Version: "27.5.1",
			})
		default:
			http.NotFound(w, r)
		}
	})
	defer cleanup()

	ctx := context.Background()
	info, err := svc.SystemInfo(ctx)
	if err != nil {
		t.Fatalf("SystemInfo failed: %v", err)
	}
	eng1 := svc.GetEngineInfoFromSystemInfo(ctx, &info)
	eng2 := svc.GetEngineInfo(ctx)

	if eng1.Version != "27.5.1" || eng2.Version != "27.5.1" {
		t.Fatalf("unexpected engine versions: %+v / %+v", eng1, eng2)
	}

	// Subsequent SystemInfo within 2s TTL should hit cache
	if _, err := svc.SystemInfo(ctx); err != nil {
		t.Fatalf("cached SystemInfo failed: %v", err)
	}

	if got := infoCalls.Load(); got != 1 {
		t.Errorf("expected 1 /info call, got %d", got)
	}
	if got := versionCalls.Load(); got != 1 {
		t.Errorf("expected 1 /version call, got %d", got)
	}
}

func TestListVolumesNonBlockingDiskUsage(t *testing.T) {
	var dfCalls atomic.Int32
	dfDone := make(chan struct{})

	svc, cleanup := newMockDockerService(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			_ = json.NewEncoder(w).Encode(volume.ListResponse{
				Volumes: []*volume.Volume{
					{Name: "vol-a", Driver: "local"},
				},
			})
		case strings.HasSuffix(r.URL.Path, "/system/df"):
			if dfCalls.Add(1) == 1 {
				defer close(dfDone)
			}
			time.Sleep(120 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(types.DiskUsage{
				Volumes: []*volume.Volume{
					{
						Name:      "vol-a",
						UsageData: &volume.UsageData{Size: 4096, RefCount: 2},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	})
	defer cleanup()

	ctx := context.Background()
	start := time.Now()
	resp, err := svc.ListVolumes(ctx)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ListVolumes failed: %v", err)
	}
	if elapsed >= 100*time.Millisecond {
		t.Errorf("expected ListVolumes to return immediately without waiting for DiskUsage, took %v", elapsed)
	}
	if len(resp.Volumes) != 1 || resp.Volumes[0].Name != "vol-a" {
		t.Fatalf("unexpected volumes response: %+v", resp.Volumes)
	}

	// Wait for background DiskUsage refresh to finish
	select {
	case <-dfDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background DiskUsage")
	}
	// Give goroutine a moment to store the map
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		resp2, err := svc.ListVolumes(ctx)
		if err != nil {
			t.Fatalf("second ListVolumes failed: %v", err)
		}
		if resp2.Volumes[0].UsageData != nil && resp2.Volumes[0].UsageData.Size == 4096 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	resp3, err := svc.ListVolumes(ctx)
	if err != nil {
		t.Fatalf("third ListVolumes failed: %v", err)
	}
	if resp3.Volumes[0].UsageData == nil || resp3.Volumes[0].UsageData.Size != 4096 {
		t.Errorf("expected cached UsageData.Size=4096, got %+v", resp3.Volumes[0].UsageData)
	}
	if got := dfCalls.Load(); got != 1 {
		t.Errorf("expected exactly 1 background /system/df call, got %d", got)
	}
}

func TestCheckImageUpdateCachingAndRawIDSkip(t *testing.T) {
	var inspectCalls atomic.Int32
	var distCalls atomic.Int32

	rawID := "sha256:" + strings.Repeat("a", 64)

	svc, cleanup := newMockDockerService(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/images/") && strings.HasSuffix(r.URL.Path, "/json"):
			inspectCalls.Add(1)
			time.Sleep(30 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(types.ImageInspect{
				ID:          rawID,
				RepoTags:    []string{"myorg/app:1.0"},
				RepoDigests: []string{"myorg/app@sha256:1111"},
			})
		case strings.Contains(r.URL.Path, "/distribution/") && strings.HasSuffix(r.URL.Path, "/json"):
			distCalls.Add(1)
			_ = json.NewEncoder(w).Encode(registry.DistributionInspect{
				Descriptor: ocispec.Descriptor{
					Digest: "sha256:1111",
				},
			})
		default:
			http.NotFound(w, r)
		}
	})
	defer cleanup()

	ctx := context.Background()

	// 1. Concurrent CheckImageUpdate calls for same ref should coalesce into 1 inspect + 1 dist call
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := svc.CheckImageUpdate(ctx, "myorg/app:1.0", "")
			if err != nil {
				t.Errorf("CheckImageUpdate failed: %v", err)
				return
			}
			if !info.UpToDate || info.Status != "up_to_date" {
				t.Errorf("expected up_to_date, got %+v", info)
			}
		}()
	}
	wg.Wait()

	// Subsequent call should hit cache
	if _, err := svc.CheckImageUpdate(ctx, "myorg/app:1.0", ""); err != nil {
		t.Fatalf("cached CheckImageUpdate failed: %v", err)
	}

	if got := inspectCalls.Load(); got != 1 {
		t.Errorf("expected 1 ImageInspect call, got %d", got)
	}
	if got := distCalls.Load(); got != 1 {
		t.Errorf("expected 1 DistributionInspect call, got %d", got)
	}

	// 2. Raw sha256 ID should skip DistributionInspect completely
	distBefore := distCalls.Load()
	rawInfo, err := svc.CheckImageUpdate(ctx, rawID, "")
	if err != nil {
		t.Fatalf("CheckImageUpdate(rawID) failed: %v", err)
	}
	if rawInfo.Status != "unknown" {
		t.Errorf("expected status unknown for raw ID, got %q", rawInfo.Status)
	}
	if distCalls.Load() != distBefore {
		t.Errorf("expected DistributionInspect to be skipped for raw sha256 ID")
	}
}
