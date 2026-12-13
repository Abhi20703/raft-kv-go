package main

import (
	"context"
	"math/rand"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/anishathalye/porcupine"
)

// maxDown is how many of the 5 servers may be crashed or partitioned at once.
// At 2, a majority is always up, so the cluster can always make progress.
const maxDown = 2

type nemesisStats struct{ crashes, partitions, restarts, reconnects int }

// runNemesis randomly crashes, restarts, partitions and reconnects servers
// until stop is closed, then heals everything.
func runNemesis(h *Harness, stop <-chan struct{}, seed int64) nemesisStats {
	rng := rand.New(rand.NewSource(seed))
	var st nemesisStats
	crashed := map[int]bool{}
	partitioned := map[int]bool{}

	for {
		select {
		case <-stop:
			for id := range crashed {
				h.RestartService(id)
				st.restarts++
			}
			for id := range partitioned {
				h.ReconnectServiceToPeers(id)
				st.reconnects++
			}
			return st
		case <-time.After(time.Duration(150+rng.Intn(350)) * time.Millisecond):
		}

		var down, up []int
		for id := 0; id < h.n; id++ {
			if crashed[id] || partitioned[id] {
				down = append(down, id)
			} else {
				up = append(up, id)
			}
		}

		// Heal one server, either because too many are down or by coin flip.
		if len(down) > 0 && (len(down) >= maxDown || rng.Intn(2) == 0) {
			id := down[rng.Intn(len(down))]
			if crashed[id] {
				h.RestartService(id)
				delete(crashed, id)
				st.restarts++
			} else {
				h.ReconnectServiceToPeers(id)
				delete(partitioned, id)
				st.reconnects++
			}
			continue
		}

		// Otherwise break one healthy server.
		id := up[rng.Intn(len(up))]
		if rng.Intn(2) == 0 {
			h.CrashService(id)
			crashed[id] = true
			st.crashes++
		} else {
			h.DisconnectServiceFromPeers(id)
			partitioned[id] = true
			st.partitions++
		}
	}
}

// finalReads reads every key once the cluster is healed and records the
// results. Any acknowledged write must show up here, so this catches lost
// writes that no concurrent read happened to expose.
func finalReads(h *Harness, rec *recorder, keys []string) {
	c := h.NewClient()
	for _, key := range keys {
		in := kvInput{Kind: opGet, Key: key}
		for attempt := 0; attempt < 5; attempt++ {
			ctx, cancel := context.WithTimeout(h.ctx, 2*time.Second)
			call := rec.now()
			v, found, err := c.Get(ctx, key)
			ret := rec.now()
			cancel()
			if err == nil {
				rec.add(porcupine.Operation{
					ClientId: 100, Input: in, Call: call,
					Output: kvOutput{Found: found, Value: v}, Return: ret,
				})
				break
			}
		}
	}
}

func TestLinearizableWithFaults(t *testing.T) {
	h := NewHarness(t, 5)
	defer h.Shutdown()
	h.CheckSingleLeader()

	seed := time.Now().UnixNano()
	if s := os.Getenv("CHAOS_SEED"); s != "" {
		seed, _ = strconv.ParseInt(s, 10, 64)
	}
	t.Logf("seed: %d", seed)
	keys := []string{"k0", "k1", "k2"}

	rec := newRecorder()
	clients := newClients(h, 4) // created before any fault is injected

	stop := make(chan struct{})
	done := make(chan struct{})
	var stats nemesisStats
	go func() {
		defer close(done)
		stats = runNemesis(h, stop, seed)
	}()

	start := time.Now()
	runWorkload(clients, rec, 80, keys, seed)
	close(stop)
	<-done
	t.Logf("workload took %v; faults: %+v", time.Since(start), stats)

	h.CheckSingleLeader()
	finalReads(h, rec, keys)
	checkLinearizable(t, rec, "faults")
}
