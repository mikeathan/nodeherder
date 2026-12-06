package settings

import "node-herder/utils/storage"

type Repository interface {
	SaveAppConfig(config *AppConfig) error
	Load() (*AppConfig, error)
	LoadBridgeConfig() (*BridgeConfig, error)
	SaveBridgeConfig(bridgeConfig *BridgeConfig) error
	SaveHubConfig(hubConfig *HubConfig) error
	LoadOrDefaultDeviceConfig(id string) (*DeviceConfig, error)
	SaveDeviceConfig(deviceConfig *DeviceConfig) error
	DeleteDeviceConfig(id string) error
	Snapshot() (storage.Snapshot, error)
	Close() error
}
