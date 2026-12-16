package entity

import "sync"

// Lobby は対戦相手を待っている人を、来た順に持つ
type Lobby[T comparable] struct {
	mu      sync.Mutex
	waiting []T
}

// Join は、待っている人がいればその相手を返す。いなければ t を待ち行列に入れて ok = false を返す
func (l *Lobby[T]) Join(t T) (opponent T, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.waiting) > 0 {
		opponent = l.waiting[0]
		l.waiting = l.waiting[1:]
		return opponent, true
	}
	l.waiting = append(l.waiting, t)
	return opponent, false
}

func (l *Lobby[T]) Leave(t T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, w := range l.waiting {
		if w == t {
			l.waiting = append(l.waiting[:i], l.waiting[i+1:]...)
			return
		}
	}
}
