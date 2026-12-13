# raft-kv-go

A Raft consensus implementation and replicated key-value store in Go.

Built by following Eli Bendersky's "Implementing Raft" series
(https://eli.thegreenplace.net/2020/implementing-raft-part-0-introduction/)
and its reference repo (https://github.com/eliben/raft).

## Progress
- [x] Part 1: leader election
- [x] Part 2: commands and log replication
- [x] Part 3: persistence and optimizations
- [x] Part 4: key-value database

## Running the tests
cd part2 && go test -race ./...

## My additions
(coming soon: fault-injection tests, benchmarks, CLI client)

## Changes from the reference implementation
- Raised leaktest timeouts from 100ms to 1s: timer-driven goroutines can take
  up to one tick to notice shutdown, which is slow under -race on Windows.
- Part 3: TestDisconnectLeaderBriefly submits to the current leader instead of
  assuming the original leader keeps its role (the disconnect leaves little
  margin before the election timeout, and a re-election is valid Raft behavior).
- Part 4: raised the client's per-request retry timeout from 50ms to 200ms.
- Part 5 delay test: the client call now has a timeout and the test asserts the error text. 
- The duplicate branch in the updater keeps ServiceID, so every service (not just server 0) replies "duplicate" correctly.