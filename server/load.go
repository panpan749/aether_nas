package main

import (
	"runtime/metrics"
	"sync"
	"time"
)

// Admission is shared by all clients. Use one-second windows so a single slow
// chunk cannot repeatedly halve the budget while the disk or CPU is busy.
type transferLoad struct {
	mu                                             sync.Mutex
	active, limit, previousMax, finished, failures int
	started                                        time.Time
	bytes                                          int64
	syncTime                                       time.Duration
	lastRate, lastCPU, lastIdle                    float64
}

func (g *transferLoad) enter(maximum int) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	if maximum != g.previousMax || g.started.IsZero() {
		g.limit = maximum
		g.previousMax = maximum
		g.started = now
	}
	if elapsed := now.Sub(g.started); elapsed >= time.Second && g.finished > 0 {
		samples := []metrics.Sample{{Name: "/cpu/classes/total:cpu-seconds"}, {Name: "/cpu/classes/idle:cpu-seconds"}}
		metrics.Read(samples)
		total, idle := samples[0].Value.Float64(), samples[1].Value.Float64()
		busy := 0.
		if g.lastCPU > 0 && total > g.lastCPU {
			busy = 1 - (idle-g.lastIdle)/(total-g.lastCPU)
		}
		g.lastCPU, g.lastIdle = total, idle
		rate := float64(g.bytes) / elapsed.Seconds()
		saturated := g.active+1 >= g.limit
		slow := saturated && g.lastRate > 0 && rate < g.lastRate*.65 && elapsed < 4*time.Second
		if g.failures*5 > g.finished || busy > .9 || g.syncTime/time.Duration(g.finished) > 100*time.Millisecond || slow {
			g.limit = max(1, g.limit-1)
		} else if saturated {
			g.limit = min(maximum, g.limit+1)
		}
		g.lastRate = rate
		g.started = now
		g.finished = 0
		g.failures = 0
		g.bytes = 0
		g.syncTime = 0
	}
	if g.active >= g.limit {
		return g.limit, false
	}
	g.active++
	return g.limit, true
}
func (g *transferLoad) leave(bytes int64, flush time.Duration, failed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	g.finished++
	g.bytes += bytes
	g.syncTime += flush
	if failed {
		g.failures++
	}
}
