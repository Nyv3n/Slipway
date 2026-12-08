package events

import "sync"

// Signal is the real service.Notifier: services call Notify after committing events, and every
// subscriber (the dispatcher, the SSE hub) gets a wake-up. Each subscriber channel has room for one
// pending wake-up and sends never block: many notifications while a subscriber is busy collapse
// into one, which is enough because subscribers always read everything after their position.
type Signal struct {
	mu   sync.Mutex
	subs []chan struct{}
}

// Subscribe returns a channel that receives a value after each Notify (coalesced).
func (s *Signal) Subscribe() <-chan struct{} {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs = append(s.subs, ch)
	s.mu.Unlock()
	return ch
}

// Notify wakes all subscribers without blocking.
func (s *Signal) Notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
