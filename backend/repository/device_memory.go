package repository

import (
	"errors"
	"fmt"
	"node-herder/models/devices"
	"sort"
	"sync"
)

type MemoryDeviceRepo struct {
	store          map[string]*devices.Device
	mutex          sync.RWMutex
	bridgeInfoList []*devices.BridgeInfo
	bridgeByID     map[string]*devices.BridgeInfo
	bridgeMutex    sync.RWMutex
	updated        map[string]bool
}

func NewMemoryDeviceRepo() devices.Repository {
	return &MemoryDeviceRepo{
		store:          map[string]*devices.Device{},
		mutex:          sync.RWMutex{},
		bridgeInfoList: []*devices.BridgeInfo{},
		bridgeByID:     map[string]*devices.BridgeInfo{},
		updated:        map[string]bool{},
	}
}

func (s *MemoryDeviceRepo) Close() error {
	return nil
}

func (s *MemoryDeviceRepo) StoreBridge(brigeInfo []*devices.BridgeInfo) error {
	s.bridgeMutex.Lock()
	defer s.bridgeMutex.Unlock()
	s.bridgeInfoList = brigeInfo
	s.bridgeByID = make(map[string]*devices.BridgeInfo, len(brigeInfo))
	for _, device := range brigeInfo {
		if device != nil {
			s.bridgeByID[device.IeeeAddress] = device
		}
	}
	return nil
}

func (s *MemoryDeviceRepo) AllBridgeInfo() ([]*devices.BridgeInfo, error) {
	s.bridgeMutex.RLock()
	defer s.bridgeMutex.RUnlock()
	return s.bridgeInfoList, nil
}

func (s *MemoryDeviceRepo) FindBridgeInfo(key string) (*devices.BridgeInfo, error) {
	s.bridgeMutex.RLock()
	defer s.bridgeMutex.RUnlock()
	if device, ok := s.bridgeByID[key]; ok {
		return device, nil
	}
	return nil, fmt.Errorf("bridge id %v not found", key)
}

func (s *MemoryDeviceRepo) Store(key string, device *devices.Device) (bool, error) {

	s.mutex.Lock()
	defer s.mutex.Unlock()

	ok := s.updated[key]
	s.store[key] = device

	s.updated[key] = true
	return !ok, nil
}

func (s *MemoryDeviceRepo) Remove(key string) error {

	s.mutex.Lock()
	defer s.mutex.Unlock()

	delete(s.store, key)
	return nil
}

func (s *MemoryDeviceRepo) FindDevice(id string) (*devices.Device, error) {

	s.mutex.RLock()
	defer s.mutex.RUnlock()

	if val, ok := s.store[id]; ok {
		return val, nil
	}

	return nil, errors.New("device not found")
}

func (s *MemoryDeviceRepo) FindDevices(ids []string) ([]*devices.Device, error) {
	ds := []*devices.Device{}

	s.mutex.RLock()
	defer s.mutex.RUnlock()

	for _, id := range ids {
		if val, ok := s.store[id]; ok {
			ds = append(ds, val)
		}
	}

	return ds, nil
}
func (s *MemoryDeviceRepo) AllDevices() ([]*devices.Device, error) {

	// sort before returning values
	s.mutex.RLock()
	defer s.mutex.RUnlock()

	keys := make([]string, 0, len(s.store))
	for k := range s.store {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	devices := make([]*devices.Device, 0, len(s.store))
	for _, key := range keys {
		device := s.store[key]
		devices = append(devices, device)
	}

	return devices, nil
}
