package main

import (
	"fmt"

	"github.com/anishathalye/porcupine"
)

type opKind int

const (
	opGet opKind = iota
	opPut
	opAppend
	opCAS
)

func (k opKind) String() string {
	return [...]string{"get", "put", "append", "cas"}[k]
}

// kvInput is one client request.
type kvInput struct {
	Kind    opKind
	Key     string
	Value   string // put/append: the value; cas: the new value
	Compare string // cas only
}

// kvOutput is what the client saw. For get this is (found, value). For
// put/append/cas it's (found, value) *before* the operation, which is what
// the service returns as the previous value.
type kvOutput struct {
	// Unknown is set when the call failed (timeout, "already completed",
	// "commit failed", ...). The operation may or may not have taken effect.
	Unknown bool
	Found   bool
	Value   string
}

// kvState is the state of a single key.
type kvState struct {
	Found bool
	Value string
}

// neverReturned is the Return timestamp for operations whose outcome is
// unknown: they could have taken effect at any later time.
const neverReturned = int64(1) << 62

var kvModel = porcupine.Model{
	// Keys are independent, so check each key separately. This keeps the
	// search fast.
	Partition: func(history []porcupine.Operation) [][]porcupine.Operation {
		byKey := make(map[string][]porcupine.Operation)
		for _, op := range history {
			k := op.Input.(kvInput).Key
			byKey[k] = append(byKey[k], op)
		}
		parts := make([][]porcupine.Operation, 0, len(byKey))
		for _, ops := range byKey {
			parts = append(parts, ops)
		}
		return parts
	},
	Init: func() interface{} { return kvState{} },
	Step: func(state, input, output interface{}) (bool, interface{}) {
		st := state.(kvState)
		in := input.(kvInput)
		out := output.(kvOutput)

		// The state after this operation, if it takes effect.
		next := st
		switch in.Kind {
		case opPut:
			next = kvState{Found: true, Value: in.Value}
		case opAppend:
			next = kvState{Found: true, Value: st.Value + in.Value}
		case opCAS:
			if st.Found && st.Value == in.Compare {
				next = kvState{Found: true, Value: in.Value}
			}
		}

		// An operation whose result we never saw can take effect at any
		// point after it was sent, so accept any output.
		if out.Unknown {
			return true, next
		}
		// Otherwise the output must equal the state *before* the operation.
		return out.Found == st.Found && out.Value == st.Value, next
	},
	DescribeOperation: func(input, output interface{}) string {
		in := input.(kvInput)
		out := output.(kvOutput)
		call := fmt.Sprintf("%v(%s)", in.Kind, in.Key)
		switch in.Kind {
		case opPut, opAppend:
			call = fmt.Sprintf("%v(%s, %q)", in.Kind, in.Key, in.Value)
		case opCAS:
			call = fmt.Sprintf("cas(%s, %q -> %q)", in.Key, in.Compare, in.Value)
		}
		if out.Unknown {
			return call + " -> ?"
		}
		if !out.Found {
			return call + " -> not found"
		}
		return fmt.Sprintf("%s -> %q", call, out.Value)
	},
	DescribeState: func(state interface{}) string {
		st := state.(kvState)
		if !st.Found {
			return "<absent>"
		}
		return fmt.Sprintf("%q", st.Value)
	},
}
