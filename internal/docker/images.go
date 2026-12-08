package docker

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/registry"
)

const (
	imageUpdateCacheTTL        = 10 * time.Minute
	imageUpdateUnknownCacheTTL = 2 * time.Minute
)

type imgUpdateCacheEntry struct {
	info      *ImageUpdateInfo
	expiresAt time.Time
}

type imgUpdateCall struct {
	done chan struct{}
	info *ImageUpdateInfo
	err  error
}

var (
	ErrImageRefRequired = errors.New("image reference is required")
	ErrImageIDRequired  = errors.New("image ID is required")
)

// EncodeRegistryAuth encodes credentials for a Docker registry into a base64-encoded JSON string
// suitable for the X-Registry-Auth header or image.PullOptions.RegistryAuth.
func EncodeRegistryAuth(username, password, serverAddress string) string {
	if username == "" && password == "" {
		return ""
	}
	authConfig := registry.AuthConfig{
		Username:      username,
		Password:      password,
		ServerAddress: serverAddress,
	}
	encoded, err := registry.EncodeAuthConfig(authConfig)
	if err != nil {
		return ""
	}
	return encoded
}

// ListImages returns a list of images configured in the docker host.
func (s *Service) ListImages(ctx context.Context) ([]image.Summary, error) {
	return s.cli.ImageList(ctx, image.ListOptions{})
}

// PullImageStream requests the docker host to pull an image from a remote registry with optional auth credentials.
// The caller is responsible for reading and closing the returned io.ReadCloser.
func (s *Service) PullImageStream(ctx context.Context, ref string, authConfig string) (io.ReadCloser, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, ErrImageRefRequired
	}
	opts := image.PullOptions{}
	if authConfig != "" {
		opts.RegistryAuth = authConfig
	}
	return s.cli.ImagePull(ctx, ref, opts)
}

// PullImage requests the docker host to pull an image from a remote registry without authentication.
// The caller is responsible for reading and closing the returned io.ReadCloser.
func (s *Service) PullImage(ctx context.Context, ref string) (io.ReadCloser, error) {
	return s.PullImageStream(ctx, ref, "")
}

// RegistryLogin authenticates with a Docker registry using the docker daemon.
func (s *Service) RegistryLogin(ctx context.Context, username, password, serverAddress string) (string, error) {
	if s.cli == nil {
		return "", errors.New("docker client not available")
	}
	auth := registry.AuthConfig{
		Username:      username,
		Password:      password,
		ServerAddress: serverAddress,
	}
	resp, err := s.cli.RegistryLogin(ctx, auth)
	if err != nil {
		return "", err
	}
	return resp.Status, nil
}

// RemoveImage removes an image from the docker host.
func (s *Service) RemoveImage(ctx context.Context, id string, force bool) error {
	if strings.TrimSpace(id) == "" {
		return ErrImageIDRequired
	}
	_, err := s.cli.ImageRemove(ctx, id, image.RemoveOptions{
		Force: force,
	})
	return err
}

// PruneImages deletes unused images from the docker host.
func (s *Service) PruneImages(ctx context.Context) (image.PruneReport, error) {
	return s.cli.ImagesPrune(ctx, filters.NewArgs())
}

// InspectImage inspects a Docker image and returns its metadata including Config.Env.
func (s *Service) InspectImage(ctx context.Context, id string) (types.ImageInspect, error) {
	if s.cli == nil {
		return types.ImageInspect{}, errors.New("docker client not available")
	}
	if strings.TrimSpace(id) == "" {
		return types.ImageInspect{}, ErrImageIDRequired
	}
	inspect, _, err := s.cli.ImageInspectWithRaw(ctx, id)
	return inspect, err
}

// GetImageEnv returns the baked environment variables of an image.
func (s *Service) GetImageEnv(ctx context.Context, id string) []string {
	if s.cli == nil || strings.TrimSpace(id) == "" {
		return []string{}
	}
	inspect, _, err := s.cli.ImageInspectWithRaw(ctx, id)
	if err != nil || inspect.Config == nil || len(inspect.Config.Env) == 0 {
		return []string{}
	}
	return inspect.Config.Env
}

// ImageUpdateInfo represents the status of a local image compared to its remote registry manifest,
// including version diffs and changelogs.
type ImageUpdateInfo struct {
	ImageRef        string             `json:"image_ref"`
	Status          string             `json:"status"` // "up_to_date", "update_available", "not_found", "unknown"
	UpToDate        bool               `json:"up_to_date"`
	LocalDigest     string             `json:"local_digest,omitempty"`
	RemoteDigest    string             `json:"remote_digest,omitempty"`
	LocalID         string             `json:"local_id,omitempty"`
	LocalVersion    string             `json:"local_version,omitempty"`
	LocalCreated    string             `json:"local_created,omitempty"`
	LocalSize       int64              `json:"local_size,omitempty"`
	SourceURL       string             `json:"source_url,omitempty"`
	ChangelogURL    string             `json:"changelog_url,omitempty"`
	HubURL          string             `json:"hub_url,omitempty"`
	Releases        []ImageReleaseNote `json:"releases,omitempty"`
	Message         string             `json:"message"`
	Error           string             `json:"error,omitempty"`
}

// isRawImageID reports whether ref is a raw digest/ID (e.g. "sha256:...", 64-char hex, or "<none>")
// rather than a repository:tag reference suitable for registry DistributionInspect.
func isRawImageID(ref string) bool {
	if strings.HasPrefix(ref, "sha256:") || strings.HasPrefix(ref, "<none>") {
		return true
	}
	if len(ref) == 64 && !strings.ContainsAny(ref, "/:") {
		for i := 0; i < len(ref); i++ {
			c := ref[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
		return true
	}
	return false
}

func cloneImageUpdateInfo(src *ImageUpdateInfo) *ImageUpdateInfo {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Releases) > 0 {
		cp.Releases = append([]ImageReleaseNote(nil), src.Releases...)
	}
	return &cp
}

// CheckImageUpdate compares the local image's digest with the registry's distribution manifest.
// Results are cached in-memory with a TTL and concurrent duplicate checks are coalesced.
func (s *Service) CheckImageUpdate(ctx context.Context, imageRef, authConfig string) (*ImageUpdateInfo, error) {
	if s == nil || s.cli == nil {
		return nil, errors.New("docker client not available")
	}
	imageRef = strings.TrimSpace(imageRef)
	if imageRef == "" {
		return nil, ErrImageRefRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cacheKey := imageRef + "\x00" + authConfig

	s.imgUpdateMu.Lock()
	if s.imgUpdateCache != nil {
		if entry, ok := s.imgUpdateCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
			cached := cloneImageUpdateInfo(entry.info)
			s.imgUpdateMu.Unlock()
			return cached, nil
		}
	}
	if s.imgUpdateInFlight != nil {
		if call, ok := s.imgUpdateInFlight[cacheKey]; ok {
			s.imgUpdateMu.Unlock()
			select {
			case <-call.done:
				return cloneImageUpdateInfo(call.info), call.err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}

	if s.imgUpdateInFlight == nil {
		s.imgUpdateInFlight = make(map[string]*imgUpdateCall)
	}
	call := &imgUpdateCall{done: make(chan struct{})}
	s.imgUpdateInFlight[cacheKey] = call
	s.imgUpdateMu.Unlock()

	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	info, err := s.checkImageUpdateUncached(runCtx, imageRef, authConfig)
	cancel()

	call.info = info
	call.err = err

	s.imgUpdateMu.Lock()
	delete(s.imgUpdateInFlight, cacheKey)
	if err == nil && info != nil {
		if s.imgUpdateCache == nil {
			s.imgUpdateCache = make(map[string]imgUpdateCacheEntry)
		}
		ttl := imageUpdateCacheTTL
		if info.Status == "unknown" {
			ttl = imageUpdateUnknownCacheTTL
		}
		s.imgUpdateCache[cacheKey] = imgUpdateCacheEntry{
			info:      cloneImageUpdateInfo(info),
			expiresAt: time.Now().Add(ttl),
		}
	}
	s.imgUpdateMu.Unlock()
	close(call.done)

	return cloneImageUpdateInfo(info), err
}

func (s *Service) checkImageUpdateUncached(ctx context.Context, imageRef, authConfig string) (*ImageUpdateInfo, error) {
	res := &ImageUpdateInfo{
		ImageRef: imageRef,
		Status:   "unknown",
	}

	// 1. Inspect local image
	inspect, _, err := s.cli.ImageInspectWithRaw(ctx, imageRef)
	if err != nil {
		res.Status = "not_found"
		res.Message = "Local image not found: " + err.Error()
		return res, nil
	}

	res.LocalID = inspect.ID
	if strings.HasPrefix(res.LocalID, "sha256:") {
		res.LocalID = res.LocalID[7:]
	}
	if len(res.LocalID) > 12 {
		res.LocalID = res.LocalID[:12]
	}
	res.LocalCreated = inspect.Created
	res.LocalSize = inspect.Size

	// Extract version, source, changelog, hub, and releases
	lVer, srcURL, clURL, hubURL, rels := ExtractImageMetadataAndChangelog(ctx, imageRef, inspect)
	res.LocalVersion = lVer
	res.SourceURL = srcURL
	res.ChangelogURL = clURL
	res.HubURL = hubURL
	res.Releases = rels

	var localDigest string
	if len(inspect.RepoDigests) > 0 {
		// e.g. "nginx@sha256:4b4976472f132e0325f4625b172a6b47c0b02018898ee3e8784a0a4cb207ebf0"
		localDigest = inspect.RepoDigests[0]
		if idx := strings.Index(localDigest, "@"); idx != -1 {
			localDigest = localDigest[idx+1:]
		}
	}
	res.LocalDigest = localDigest

	// Skip DistributionInspect for raw image IDs or untagged local images (avoids "no manifest found for full image ID")
	if isRawImageID(imageRef) || (len(inspect.RepoTags) == 0 && len(inspect.RepoDigests) == 0) {
		res.Status = "unknown"
		res.Message = "Cannot check updates for untagged image ID"
		return res, nil
	}

	// 2. Query registry distribution manifest without pulling
	dist, err := s.cli.DistributionInspect(ctx, imageRef, authConfig)
	if err != nil {
		res.Status = "unknown"
		res.Error = err.Error()
		res.Message = "Could not reach registry: " + err.Error()
		return res, nil
	}

	remoteDigest := string(dist.Descriptor.Digest)
	res.RemoteDigest = remoteDigest

	// 3. Compare remote digest with all RepoDigests of the local image
	match := false
	if remoteDigest != "" {
		for _, rd := range inspect.RepoDigests {
			if strings.HasSuffix(rd, "@"+remoteDigest) || rd == remoteDigest {
				match = true
				break
			}
		}
		if !match && localDigest != "" && localDigest == remoteDigest {
			match = true
		}
	}

	if match {
		res.Status = "up_to_date"
		res.UpToDate = true
		res.Message = "Image is up to date"
	} else if remoteDigest != "" {
		res.Status = "update_available"
		res.UpToDate = false
		res.Message = "A newer image version is available on the registry"
	} else {
		res.Status = "unknown"
		res.Message = "Unable to determine remote image digest"
	}

	return res, nil
}


