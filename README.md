# raft-kv-go

A Raft consensus implementation and a replicated key-value store in Go, with a fault-injection test suite that checks the store for linearizability while servers crash, restart and get partitioned.

It follows Eli Bendersky's [Implementing Raft](https://eli.thegreenplace.net/2020/implementing-raft-part-0-introduction/) series and his reference repository [eliben/raft](https://github.com/eliben/raft). I typed the implementation part by part, then extended and hardened it. The [Credits](#credits) section says which parts are his and which are mine.

## Highlights

- **Linearizability under faults.** A 5-server cluster and 4 concurrent clients run while a nemesis randomly crashes, restarts and partitions servers. Porcupine checks the recorded history.
- **20 consecutive runs passed** with the race detector on: about 6,000 operations, about 225 crashes and 230 partitions.
- **The test is shown to be able to fail.** Two deliberately planted bugs (stale reads, deduplication disabled) were each caught on the first run.
- **A real bug found and fixed in Raft:** a close-versus-send race on a channel in `Stop()`, found by the race detector under the chaos test.

## Parts

All parts are complete.

| Part | What it adds | Folder |
|---|---|---|
| 1 | Leader election | `part1` |
| 2 | Commands and log replication | `part2` |
| 3 | Persistence and optimizations | `part3/raft` |
| 4 | Replicated key-value service and client | `part4kv` |
| 5 | Exactly-once delivery (client and request IDs), Append, and my linearizability and fault-injection tests | `part5kv` |

Each folder is its own Go module under my own module path. `part4kv` and `part5kv` use a `replace` directive to pick up `part3/raft`. `docs/` holds the screenshots used in this README.

## What I added

The tutorial gives you a working Raft implementation and key-value store, with unit and system tests. This is the new code I wrote on top of it, all in `part5kv`:

| Area | What I built | Where |
|---|---|---|
| Correctness checking | A sequential model of the store (get, put, append, cas) for the [Porcupine](https://github.com/anishathalye/porcupine) linearizability checker. It is split per key, and it can represent a write whose outcome the client never saw. Five sanity tests show the model accepts legal histories and rejects stale reads and invented values. | `kvmodel_test.go`, `kvmodel_sanity_test.go` |
| Workload | Concurrent clients sending random operations with unique values, recording every operation's call time, return time, input and output | `kvworkload_test.go` |
| Fault injection | A "nemesis" that randomly crashes, restarts and partitions servers (at most 2 of 5 down) while the workload runs, then heals the cluster and reads every key. Runs are reproducible with a seed, and a failing history is written out as an HTML visualization. | `kvnemesis_test.go` |
| Validating the test itself | Two deliberate bugs, each caught on the first run. See [Sabotage runs](#does-the-test-catch-real-bugs-sabotage-runs). | `part5kv` |

My changes to the reference code itself, including a Raft bug fix, are listed in [Changes to the reference code](#changes-to-the-reference-code).

## Architecture

- Every write and read goes through the Raft log, so reads are linearizable (and slower than they could be, because no read optimizations are implemented).
- A client attaches `(clientID, requestID)` to each request and reuses the same IDs when it retries. The updater applies a command only if its `requestID` is higher than the last one applied for that client, so a retry never executes twice.
- On restart, a service rebuilds its data store and its deduplication table by replaying the committed log.

## Running the tests

Requires Go. The race detector needs a C compiler (on Windows, install a MinGW-w64 gcc). Developed and tested on Windows.

```
# Raft itself
cd part3/raft
go test -race -count=3 ./...

# Key-value store: unit, system and fault-injection tests
cd part5kv
go test -race ./...

# Only the fault-injection linearizability test, verbose
go test -race -v -run TestLinearizableWithFaults -timeout 120s .

# Reproduce a run with a specific seed (printed at the start of each run)
CHAOS_SEED=1797170411821025500 go test -race -v -run TestLinearizableWithFaults .
```

On PowerShell, set the seed first with `$env:CHAOS_SEED = "1797170411821025500"`.

## How the fault-injection test works

`TestLinearizableWithFaults` (in `part5kv`) does the following:

1. Starts a 5-server cluster and 4 concurrent clients. Each client sends about 80 random `get`, `put`, `append` and `cas` operations on 3 keys. Written values are unique, so a read tells you exactly which writes it observed.
2. While the clients run, a nemesis goroutine randomly crashes and restarts servers and partitions them from their peers. At most 2 of the 5 servers are down at once, so a majority is always available and the cluster can always make progress.
3. Every operation is recorded with its call time, return time, input and output. A failed write is recorded as an operation with an unknown outcome that may take effect at any later time. A failed read has no effect and is dropped.
4. After the faults stop and the cluster heals, the test reads every key once more, so a lost write shows up even if no concurrent read happened to observe it.
5. The history is checked against a sequential model of the store with Porcupine. If it is not linearizable, an HTML visualization of the failure is written to disk.

## Results

**20 consecutive runs passed** with the race detector enabled: about 6,000 operations, about 225 crashes and 230 partitions in total (roughly 8 to 19 crashes and 7 to 17 partitions per run). Between 4% and 15% of the operations in a run were writes with an unknown outcome.

## Does the test catch real bugs? Sabotage runs

A test that has never failed has not shown that it can. I planted two bugs on purpose, one at a time, and checked that the test noticed:

| Planted bug | Result |
|---|---|
| `handleGet` answers from the local store without going through Raft (stale reads) | Failed on the first run: history not linearizable |
| The duplicate-request check in the updater is disabled | Failed on the first run: history not linearizable |

![Porcupine rejecting a history when deduplication is disabled](docs/sabotage-no-dedup.png)

With deduplication disabled, a retried append is applied twice, so later reads see `c2.34;c2.34;`. No single execution of these operations can produce that value. The red box marks the first operation Porcupine could not place.

Each sabotage was reverted afterwards, and the test passed again.

## Changes to the reference code

| Change | Why |
|---|---|
| Fixed a race between `Stop()` and commit notifications in Raft (`part3/raft/raft.go`). A leader goroutine could send on `newCommitReadyChan` just as `Stop()` closed it. Notifications now go through `notifyCommitReady`, which sends non-blockingly while holding the lock that `Stop()` also holds when it closes the channel. | The race detector flagged it during the chaos test. The worst case is a send on closed channel panic. |
| The client moves on to the next server on any transport error, not just on timeouts (`part5kv/kvclient`). | A crashed server returns "connection refused" immediately. Without this, a client would give up while healthy servers were available. |
| `TestDisconnectLeaderBriefly` submits to the current leader after the brief disconnect (`part3/raft`). | The original test assumed the old leader keeps its role, but the 90 ms disconnect leaves only a few milliseconds before a follower's election timeout. In my logs, a follower won an election and the old leader correctly stepped down. |
| Leak-check timeouts raised from 100 ms to 1 s in the tests. | Timer-driven goroutines can take up to one tick to notice shutdown, which is slower under `-race` on Windows. |
| Client retry timeout raised from 50 ms to 200 ms (`part4kv`, `part5kv`). | On a slow machine, the 50 ms timeout caused retries that Part 4 (no deduplication) applied twice. |
| `TestAppendLinearizableAfterDelay` uses a bounded context and asserts the error text. | Without a deadline, a client stuck in its retry loop makes the test hang instead of failing. |

I diagnosed failures from logs and the Raft log visualizer instead of by retrying. That is how I found the follower winning an election inside the "brief disconnect" window.

## Limitations

What these tests do not cover:

- **"Crash" means a graceful shutdown and restart.** The harness stops the service and its Raft server cleanly, and Raft's persistent state lives in memory inside the harness, so it survives the restart. There is no `kill -9`, no torn or partial disk writes and no disk corruption.
- **Faults are whole-server events.** There is no message loss, delay, duplication or reordering inside the network, and no one-way partitions.
- **At most 2 of 5 servers are down at once.** Behavior without a quorum is not exercised.
- **Unknown writes weaken the check.** The checker has to accept any outcome for a write whose result the client never saw. Bugs hidden behind those operations can go undetected.
- **Short histories.** About 300 operations on 3 keys per run. Linearizability checking gets expensive as histories grow.
- **A passing run is evidence, not proof.**

Known behavior and missing features:

- A request retried after its first attempt committed returns an error ("already completed") instead of the original result. In one log, a retried request was detected as a duplicate while its reply never reached the waiting handler. Storing the last response per client and replaying it would fix this.
- Not implemented: snapshots and log compaction, cluster membership changes, read optimizations, authentication or TLS.

## Credits

- **Eli Bendersky**, [Implementing Raft](https://eli.thegreenplace.net/2020/implementing-raft-part-0-introduction/) and [eliben/raft](https://github.com/eliben/raft), which is released under the Unlicense. From it: the Raft implementation (parts 1 to 3), the key-value service and client (part 4), the exactly-once mechanism and Append (part 5), and the test harness (`testharness.go`) and the system tests that come with each part.
- **Anish Athalye**, [Porcupine](https://github.com/anishathalye/porcupine), the linearizability checker.
- **Mine:** the linearizability model, the workload, the fault injection, the sabotage runs, and the fixes listed above. See [What I added](#what-i-added).
