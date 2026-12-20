package runtime

import (
	model "node-herder/models/integrations"
	"node-herder/utils"
	"time"
)

// PublicationEvent describes one committed, projected capability snapshot publication by a
// non-local provider. The Resource is the validated normalized snapshot; callers must not
// mutate it. Observers receive events synchronously after the service lock is released and
// must return promptly (queueing any slow work to their own bounded owner).
type PublicationEvent struct {
	InstanceID      string
	ContractVersion string
	Revision        uint64
	Resource        model.Resource
	At              time.Time
}

// SetPublicationObserver installs the single post-commit publication observer. Nil clears it.
// Registration and clearing are safe against concurrent publication. The observer runs
// synchronously on the publishing worker, so it must only enqueue or perform bounded work.
func (s *Service) SetPublicationObserver(observer func(PublicationEvent)) {
	s.observerMu.Lock()
	s.publicationObserver = observer
	s.observerMu.Unlock()
}

// emitPublication invokes the registered observer outside the service mutex. Panics are
// contained so a faulty observer cannot crash a provider worker; only the bounded error is
// logged (never provider or household values).
func (s *Service) emitPublication(event PublicationEvent) {
	s.observerMu.RLock()
	observer := s.publicationObserver
	s.observerMu.RUnlock()
	if observer == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			utils.LogErrorf("integration publication observer panicked: %v", recovered)
		}
	}()
	observer(event)
}
