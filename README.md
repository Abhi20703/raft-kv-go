# raft-kv-go

A Raft consensus implementation and replicated key-value store in Go.

Built by following Eli Bendersky's "Implementing Raft" series
(https://eli.thegreenplace.net/2020/implementing-raft-part-0-introduction/)
and its reference repo (https://github.com/eliben/raft).

## Progress
- [x] Part 1: leader election
- [x] Part 2: commands and log replication
- [ ] Part 3: persistence and optimizations
- [ ] Part 4: key-value database

## Running the tests
cd part2 && go test -race ./...

## My additions
(coming soon: fault-injection tests, benchmarks, CLI client)