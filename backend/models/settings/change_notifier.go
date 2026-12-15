package settings

import (
	"errors"
	"sync"

	"node-herder/utils/storage"
)

// changeNotifier calls listeners after every successful settings write. AppConfigCache wraps its
// repository with notifyingRepository so every save path, current and future, reports a change
// without each mutator having to remember to (spec 075 AC-18).
type changeNotifier struct {
	mu        sync.RWMutex
	listeners []func()
}

func (n *changeNotifier) register(listener func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.listeners = append(n.listeners, listener)
}

func (n *changeNotifier) notify() {
	n.mu.RLock()
	listeners := n.listeners
	n.mu.RUnlock()
	for _, listener := range listeners {
		listener()
	}
}

// notifyingRepository forwards to the wrapped Repository and notifies after successful writes.
// Listeners run while the cache lock may be held, so they must be quick and must not call back
// into AppConfigCache.
type notifyingRepository struct {
	Repository
	notifier *changeNotifier
}

func (r *notifyingRepository) after(err error) error {
	if err == nil {
		r.notifier.notify()
	}
	return err
}

func (r *notifyingRepository) SaveAppConfig(config *AppConfig) error {
	return r.after(r.Repository.SaveAppConfig(config))
}

func (r *notifyingRepository) SaveBridgeConfig(config *BridgeConfig) error {
	return r.after(r.Repository.SaveBridgeConfig(config))
}

func (r *notifyingRepository) SaveHubConfig(config *HubConfig) error {
	return r.after(r.Repository.SaveHubConfig(config))
}

func (r *notifyingRepository) SaveDeviceConfig(config *DeviceConfig) error {
	return r.after(r.Repository.SaveDeviceConfig(config))
}

func (r *notifyingRepository) DeleteDeviceConfig(id string) error {
	return r.after(r.Repository.DeleteDeviceConfig(id))
}

// Compact forwards to a backing repository that supports online compaction without
// notifying config listeners (compaction does not change settings values).
func (r *notifyingRepository) Compact() (storage.CompactionResult, error) {
	if compactor, ok := r.Repository.(interface {
		Compact() (storage.CompactionResult, error)
	}); ok {
		return compactor.Compact()
	}
	return storage.CompactionResult{}, errors.New("settings storage cannot be compacted")
}
