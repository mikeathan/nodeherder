package store

import (
	"context"
	"fmt"
	metrics "node-herder/internal/metrics/storage"
	"node-herder/models/settings"
	"node-herder/repository"
)

func Create(ctx context.Context) (AppStore, error) {

	devicesRepo := repository.NewMemoryDeviceRepo()
	metricsRepo, err := metrics.NewMetricsRepo()
	if err != nil {
		return nil, fmt.Errorf("loading metrics repository failed: %v", err.Error())
	}

	assistantRepo, err := repository.NewAssistantRepo()
	if err != nil {
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading assistant repository failed: %v", err.Error())
	}

	configRepo, err := repository.NewFileSettingsRepo()
	if err != nil {
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading settings repository failed: %v", err.Error())
	}
	// Build Tasks
	tasks := []settings.Task{DefaultMetricsCleanupTask(ctx, metricsRepo), DefaultRemoteLoggerTask()}

	configCache, err := settings.NewAppConfigCache(configRepo, tasks)
	if err != nil {
		_ = configRepo.Close()
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, fmt.Errorf("loading settings cache failed: %v", err.Error())
	}

	appStore, err := NewAppStore(devicesRepo, metricsRepo, configCache, assistantRepo)
	if err != nil {
		_ = configCache.Close()
		_ = assistantRepo.Close()
		_ = metricsRepo.Close()
		return nil, err
	}
	return appStore, nil
}
