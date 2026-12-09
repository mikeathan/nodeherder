package store

import (
	"context"
	"fmt"
	metrics "node-herder/internal/metrics/storage"
	"node-herder/models/settings"
	"node-herder/repository"
)

func Create(ctx context.Context) (AppStore, error) {

	devicesRepo, err := repository.NewFileDeviceRepo()
	if err != nil {
		return nil, fmt.Errorf("loading device repository failed: %w", err)
	}
	metricsRepo, err := metrics.NewMetricsRepo()
	if err != nil {
		_ = devicesRepo.Close()
		return nil, fmt.Errorf("loading metrics repository failed: %w", err)
	}

	assistantRepo, err := repository.NewAssistantRepo()
	if err != nil {
		_ = devicesRepo.Close()
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading assistant repository failed: %w", err)
	}

	configRepo, err := repository.NewFileSettingsRepo()
	if err != nil {
		_ = devicesRepo.Close()
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading settings repository failed: %w", err)
	}
	// Build Tasks
	tasks := []settings.Task{DefaultMetricsCleanupTask(ctx, metricsRepo), DefaultRemoteLoggerTask()}

	configCache, err := settings.NewAppConfigCache(configRepo, tasks)
	if err != nil {
		_ = devicesRepo.Close()
		_ = configRepo.Close()
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading settings cache failed: %w", err)
	}

	appStore, err := NewAppStore(devicesRepo, metricsRepo, configCache, assistantRepo)
	if err != nil {
		_ = devicesRepo.Close()
		_ = configCache.Close()
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, err
	}
	return appStore, nil
}
