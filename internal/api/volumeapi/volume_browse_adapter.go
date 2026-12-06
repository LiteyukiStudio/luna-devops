package volumeapi

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
)

type volumeBrowseDownloadStream interface {
	io.ReadCloser
	Wait() (volumebrowse.DownloadResult, error)
}

type apiVolumeBrowseDownloadStream struct {
	stream *kubeprovider.VolumeBrowseDownloadStream
}

func (s *apiVolumeBrowseDownloadStream) Read(p []byte) (int, error) {
	return s.stream.Reader.Read(p)
}

func (s *apiVolumeBrowseDownloadStream) Close() error {
	return s.stream.Close()
}

func (s *apiVolumeBrowseDownloadStream) Wait() (volumebrowse.DownloadResult, error) {
	result, err := s.stream.Wait()
	if err != nil {
		return result, mapVolumeBrowseProviderError(err)
	}
	return result, nil
}

type volumeBrowseService interface {
	BrowseDirectory(ctx context.Context, projectVolume model.ProjectVolume, path string, limit int) (volumebrowse.BrowseResult, error)
	PreviewFile(ctx context.Context, projectVolume model.ProjectVolume, path string, maxBytes int64) (volumebrowse.PreviewResult, error)
	OpenFileDownload(ctx context.Context, projectVolume model.ProjectVolume, path string, maxBytes int64) (volumeBrowseDownloadStream, error)
	CloseSession(ctx context.Context, projectVolume model.ProjectVolume) error
}

type volumeBrowseAdapter struct {
	clusters         *projectVolumeClusterAdapter
	image            string
	maxDownloadBytes int64
}

func NewVolumeBrowseAdapter(clusterAdapter *ProjectVolumeClusterAdapter, image string, maxDownloadBytes int64) *VolumeBrowseAdapter {
	if maxDownloadBytes <= 0 {
		maxDownloadBytes = volumebrowse.DefaultDownloadMaxBytes
	}
	return &volumeBrowseAdapter{
		clusters:         clusterAdapter,
		image:            strings.TrimSpace(image),
		maxDownloadBytes: maxDownloadBytes,
	}
}

func (adapter *volumeBrowseAdapter) BrowseDirectory(ctx context.Context, projectVolume model.ProjectVolume, targetPath string, limit int) (volumebrowse.BrowseResult, error) {
	client, target, err := adapter.ensureReady(ctx, projectVolume)
	if err != nil {
		return volumebrowse.BrowseResult{}, err
	}
	result, err := client.BrowseVolumeDirectory(ctx, target, targetPath, limit)
	if errors.Is(err, kubeprovider.ErrVolumeBrowseNotReady) {
		client, target, err = adapter.ensureReady(ctx, projectVolume)
		if err != nil {
			return volumebrowse.BrowseResult{}, err
		}
		result, err = client.BrowseVolumeDirectory(ctx, target, targetPath, limit)
	}
	if err != nil {
		return volumebrowse.BrowseResult{}, mapVolumeBrowseProviderError(err)
	}
	return result, nil
}

func (adapter *volumeBrowseAdapter) PreviewFile(ctx context.Context, projectVolume model.ProjectVolume, targetPath string, maxBytes int64) (volumebrowse.PreviewResult, error) {
	client, target, err := adapter.ensureReady(ctx, projectVolume)
	if err != nil {
		return volumebrowse.PreviewResult{}, err
	}
	result, err := client.PreviewVolumeFile(ctx, target, targetPath, maxBytes)
	if errors.Is(err, kubeprovider.ErrVolumeBrowseNotReady) {
		client, target, err = adapter.ensureReady(ctx, projectVolume)
		if err != nil {
			return volumebrowse.PreviewResult{}, err
		}
		result, err = client.PreviewVolumeFile(ctx, target, targetPath, maxBytes)
	}
	if err != nil {
		return volumebrowse.PreviewResult{}, mapVolumeBrowseProviderError(err)
	}
	return result, nil
}

func (adapter *volumeBrowseAdapter) OpenFileDownload(ctx context.Context, projectVolume model.ProjectVolume, targetPath string, maxBytes int64) (volumeBrowseDownloadStream, error) {
	if maxBytes <= 0 || maxBytes > adapter.maxDownloadBytes {
		maxBytes = adapter.maxDownloadBytes
	}
	client, target, err := adapter.ensureReady(ctx, projectVolume)
	if err != nil {
		return nil, err
	}
	stream, err := client.OpenVolumeFileDownload(ctx, target, targetPath, maxBytes)
	if errors.Is(err, kubeprovider.ErrVolumeBrowseNotReady) {
		client, target, err = adapter.ensureReady(ctx, projectVolume)
		if err != nil {
			return nil, err
		}
		stream, err = client.OpenVolumeFileDownload(ctx, target, targetPath, maxBytes)
	}
	if err != nil {
		return nil, mapVolumeBrowseProviderError(err)
	}
	return &apiVolumeBrowseDownloadStream{stream: stream}, nil
}

func (adapter *volumeBrowseAdapter) CloseSession(ctx context.Context, projectVolume model.ProjectVolume) error {
	if adapter == nil || adapter.clusters == nil {
		return nil
	}
	client, err := adapter.clusters.clientForCluster(ctx, projectVolume.ClusterID)
	if err != nil {
		return &volumebrowse.Error{Code: volumebrowse.CodeUnavailable, Message: "runtime cluster is unavailable", Cause: err}
	}
	if err := client.CleanupVolumeBrowsePod(ctx, projectVolume.Namespace, projectVolume.ID); err != nil {
		return mapVolumeBrowseProviderError(err)
	}
	return nil
}

func (adapter *volumeBrowseAdapter) ensureReady(ctx context.Context, projectVolume model.ProjectVolume) (*kubeprovider.Client, kubeprovider.VolumeBrowseTarget, error) {
	if adapter == nil || adapter.clusters == nil || adapter.image == "" {
		return nil, kubeprovider.VolumeBrowseTarget{}, &volumebrowse.Error{
			Code:    volumebrowse.CodeUnavailable,
			Message: "volume file browsing is not configured",
		}
	}
	if projectVolume.VolumeMode == model.ProjectVolumeModeBlock {
		return nil, kubeprovider.VolumeBrowseTarget{}, &volumebrowse.Error{
			Code:    volumebrowse.CodeBlockModeUnsupported,
			Message: "block mode volumes do not support file browsing",
		}
	}
	client, err := adapter.clusters.clientForCluster(ctx, projectVolume.ClusterID)
	if err != nil {
		return nil, kubeprovider.VolumeBrowseTarget{}, &volumebrowse.Error{
			Code:    volumebrowse.CodeUnavailable,
			Message: "runtime cluster is unavailable",
			Cause:   err,
		}
	}
	_, err = client.EnsureVolumeBrowsePod(ctx, kubeprovider.VolumeBrowseSpec{
		ProjectID:       projectVolume.ProjectID,
		ProjectVolumeID: projectVolume.ID,
		Namespace:       projectVolume.Namespace,
		ClaimName:       projectVolume.ClaimName,
		AccessMode:      projectVolume.AccessMode,
		VolumeMode:      projectVolume.VolumeMode,
		Image:           adapter.image,
	})
	if err != nil {
		return nil, kubeprovider.VolumeBrowseTarget{}, mapVolumeBrowseProviderError(err)
	}
	return client, kubeprovider.VolumeBrowseTarget{
		Namespace:       projectVolume.Namespace,
		ProjectID:       projectVolume.ProjectID,
		ProjectVolumeID: projectVolume.ID,
	}, nil
}

func mapVolumeBrowseProviderError(err error) error {
	if err == nil {
		return nil
	}
	if code := volumebrowse.ErrorCode(err); code != "" {
		return err
	}
	switch {
	case errors.Is(err, kubeprovider.ErrVolumeBrowseBlockUnsupported):
		return &volumebrowse.Error{Code: volumebrowse.CodeBlockModeUnsupported, Message: "block mode volumes do not support file browsing", Cause: err}
	case errors.Is(err, kubeprovider.ErrVolumeBrowseExclusiveMount):
		return &volumebrowse.Error{Code: volumebrowse.CodeExclusiveMountActive, Message: "volume is exclusively mounted by an active workload", Cause: err}
	case errors.Is(err, kubeprovider.ErrVolumeBrowseNotReady):
		return &volumebrowse.Error{Code: volumebrowse.CodeSessionNotReady, Message: "volume browse session is not ready", Cause: err}
	case errors.Is(err, kubeprovider.ErrVolumeBrowseConflict), errors.Is(err, kubeprovider.ErrInvalidVolumeBrowseSpec):
		return &volumebrowse.Error{Code: volumebrowse.CodeUnavailable, Message: "volume browse session is unavailable", Cause: err}
	default:
		return &volumebrowse.Error{Code: volumebrowse.CodeUnavailable, Message: "volume browse session is unavailable", Cause: err}
	}
}

var _ volumeBrowseService = (*volumeBrowseAdapter)(nil)
