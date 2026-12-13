package main

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/Abhi20703/raft-kv-go/part5kv/kvclient"
	"github.com/anishathalye/porcupine"
)

// opTimeout bounds each client operation. An operation that doesn't finish
// in time is recorded as "unknown".
const opTimeout = time.Second

// recorder collects the history of client operations.
type recorder struct {
	mu    sync.Mutex
	start time.Time
	ops   []porcupine.Operation
}

func newRecorder() *recorder { return &recorder{start: time.Now()} }

// now returns a monotonic timestamp: nanoseconds since the recorder started.
func (r *recorder) now() int64 { return time.Since(r.start).Nanoseconds() }

func (r *recorder) add(op porcupine.Operation) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ops = append(r.ops, op)
}

func (r *recorder) history() []porcupine.Operation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]porcupine.Operation(nil), r.ops...)
}

// runWorker sends n random operations through client c and records them.
func runWorker(c *kvclient.KVClient, rec *recorder, id int, keys []string, n int, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	lastSeen := make(map[string]string) // last value of a key this client read

	for i := 0; i < n; i++ {
		key := keys[rng.Intn(len(keys))]
		in := kvInput{Key: key}
		unique := fmt.Sprintf("c%d.%d;", id, i) // every written value is unique

		switch p := rng.Intn(100); {
		case p < 40:
			in.Kind = opGet
		case p < 60:
			in.Kind, in.Value = opPut, unique
		case p < 90:
			in.Kind, in.Value = opAppend, unique
		default:
			in.Kind, in.Compare, in.Value = opCAS, lastSeen[key], unique
		}

		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		var (
			val   string
			found bool
			err   error
		)
		call := rec.now()
		switch in.Kind {
		case opGet:
			val, found, err = c.Get(ctx, key)
		case opPut:
			val, found, err = c.Put(ctx, key, in.Value)
		case opAppend:
			val, found, err = c.Append(ctx, key, in.Value)
		case opCAS:
			val, found, err = c.CAS(ctx, key, in.Compare, in.Value)
		}
		ret := rec.now()
		cancel()

		switch {
		case err == nil:
			rec.add(porcupine.Operation{
				ClientId: id, Input: in, Call: call,
				Output: kvOutput{Found: found, Value: val}, Return: ret,
			})
			if in.Kind == opGet && found {
				lastSeen[key] = val
			}
		case in.Kind == opGet:
			// A failed read has no effect on the store, so it is left out of
			// the history.
		default:
			// A failed write may or may not have been applied.
			rec.add(porcupine.Operation{
				ClientId: id, Input: in, Call: call,
				Output: kvOutput{Unknown: true}, Return: neverReturned,
			})
		}

		time.Sleep(time.Duration(rng.Intn(5)) * time.Millisecond)
	}
}

// runWorkload runs nClients concurrent workers, each sending opsPerClient
// operations, and waits for all of them. Clients are created up front, before
// any fault injection starts.
func newClients(h *Harness, n int) []*kvclient.KVClient {
	clients := make([]*kvclient.KVClient, n)
	for i := range clients {
		clients[i] = h.NewClientWithRandomAddrsOrder()
	}
	return clients
}

func runWorkload(clients []*kvclient.KVClient, rec *recorder, opsPerClient int, keys []string, seed int64) {
	var wg sync.WaitGroup
	for i := range clients {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			runWorker(clients[id], rec, id, keys, opsPerClient, seed+int64(id))
		}(i)
	}
	wg.Wait()
}

func countUnknown(ops []porcupine.Operation) int {
	n := 0
	for _, op := range ops {
		if op.Output.(kvOutput).Unknown {
			n++
		}
	}
	return n
}

// checkLinearizable runs Porcupine on the recorded history. If it isn't
// linearizable, it writes an HTML visualization and fails the test.
func checkLinearizable(t *testing.T, rec *recorder, name string) {
	t.Helper()
	ops := rec.history()
	checkStart := time.Now()
	res, info := porcupine.CheckOperationsVerbose(kvModel, ops, 30*time.Second)
	t.Logf("%s: %d operations (%d unknown), result: %v, check took %v",
		name, len(ops), countUnknown(ops), res, time.Since(checkStart))

	switch res {
	case porcupine.Ok:
	case porcupine.Illegal:
		path := fmt.Sprintf("linearizability-%s.html", name)
		if err := porcupine.VisualizePath(kvModel, info, path); err != nil {
			t.Errorf("writing visualization: %v", err)
		}
		t.Fatalf("history is NOT linearizable; visualization written to %s", path)
	default:
		t.Errorf("linearizability check timed out; use a smaller workload")
	}
}

func TestLinearizableNoFaults(t *testing.T) {
	h := NewHarness(t, 5)
	defer h.Shutdown()
	h.CheckSingleLeader()

	seed := time.Now().UnixNano()
	t.Logf("workload seed: %d", seed)

	rec := newRecorder()
	start := time.Now()
	runWorkload(newClients(h, 4), rec, 60, []string{"k0", "k1", "k2"}, seed)
	t.Logf("workload took %v", time.Since(start))

	// With no faults almost every operation should succeed. If many are
	// unknown, a "linearizable" result proves very little.
	ops := rec.history()
	if u := countUnknown(ops); u > len(ops)/10 {
		t.Errorf("too many unknown operations (%d of %d)", u, len(ops))
	}

	checkLinearizable(t, rec, "nofaults")
}
