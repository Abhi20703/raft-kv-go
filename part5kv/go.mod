module github.com/Abhi20703/raft-kv-go/part5kv

go 1.27.5

replace github.com/Abhi20703/raft-kv-go/part3/raft => ../part3/raft

require (
	github.com/Abhi20703/raft-kv-go/part3/raft v0.0.0-00010101000000-000000000000
	github.com/anishathalye/porcupine v1.3.1
	github.com/fortytw2/leaktest v1.3.0
)
