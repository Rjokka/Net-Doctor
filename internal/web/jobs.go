package web

import (
	"context"
	"sync"
	"time"
)

type jobEvent struct {
	Name string
	Data any
}

type job struct {
	id string

	mu        sync.Mutex
	events    []jobEvent
	subs      map[chan jobEvent]struct{}
	done      bool
	cancelled bool
	cancel    context.CancelFunc
}

func newJob(id string, cancel context.CancelFunc) *job {
	return &job{
		id:     id,
		subs:   map[chan jobEvent]struct{}{},
		cancel: cancel,
	}
}

func (j *job) publish(name string, data any) {
	ev := jobEvent{Name: name, Data: data}
	j.mu.Lock()
	j.events = append(j.events, ev)
	for ch := range j.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	j.mu.Unlock()
}

func (j *job) markDone() {
	j.mu.Lock()
	j.done = true
	j.mu.Unlock()
}

func (j *job) isDone() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done
}

func (j *job) cancelJob() {
	j.mu.Lock()
	j.cancelled = true
	j.mu.Unlock()
	if j.cancel != nil {
		j.cancel()
	}
}

type jobManager struct {
	mu   sync.Mutex
	jobs map[string]*job
}

func newJobManager() *jobManager {
	return &jobManager{jobs: map[string]*job{}}
}

func (m *jobManager) add(j *job) {
	m.mu.Lock()
	m.jobs[j.id] = j
	m.mu.Unlock()
	// 清理 10 分钟前的旧任务，避免无限增长
	go func() {
		time.Sleep(10 * time.Minute)
		m.mu.Lock()
		delete(m.jobs, j.id)
		m.mu.Unlock()
	}()
}

func (m *jobManager) get(id string) *job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[id]
}
