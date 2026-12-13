package main

import (
	"testing"

	"github.com/anishathalye/porcupine"
)

func op(client int, in kvInput, call int64, out kvOutput, ret int64) porcupine.Operation {
	return porcupine.Operation{ClientId: client, Input: in, Call: call, Output: out, Return: ret}
}

func TestKVModelSequentialLegal(t *testing.T) {
	ops := []porcupine.Operation{
		op(0, kvInput{Kind: opPut, Key: "x", Value: "a"}, 0, kvOutput{Found: false}, 10),
		op(1, kvInput{Kind: opGet, Key: "x"}, 20, kvOutput{Found: true, Value: "a"}, 30),
	}
	if !porcupine.CheckOperations(kvModel, ops) {
		t.Fatal("expected linearizable")
	}
}

func TestKVModelStaleReadIsIllegal(t *testing.T) {
	// The put finished at t=10, so a get that starts at t=20 can't miss it.
	ops := []porcupine.Operation{
		op(0, kvInput{Kind: opPut, Key: "x", Value: "a"}, 0, kvOutput{Found: false}, 10),
		op(1, kvInput{Kind: opGet, Key: "x"}, 20, kvOutput{Found: false}, 30),
	}
	if porcupine.CheckOperations(kvModel, ops) {
		t.Fatal("expected NOT linearizable")
	}
}

func TestKVModelConcurrentOverlapLegal(t *testing.T) {
	// The get overlaps the put, so seeing either state is fine.
	for _, seen := range []kvOutput{{Found: false}, {Found: true, Value: "a"}} {
		ops := []porcupine.Operation{
			op(0, kvInput{Kind: opPut, Key: "x", Value: "a"}, 0, kvOutput{Found: false}, 30),
			op(1, kvInput{Kind: opGet, Key: "x"}, 10, seen, 20),
		}
		if !porcupine.CheckOperations(kvModel, ops) {
			t.Fatalf("expected linearizable with get=%+v", seen)
		}
	}
}

func TestKVModelUnknownWriteBothOutcomesLegal(t *testing.T) {
	// A failed append may or may not have taken effect.
	for _, seen := range []string{"a", "ab"} {
		ops := []porcupine.Operation{
			op(0, kvInput{Kind: opPut, Key: "x", Value: "a"}, 0, kvOutput{Found: false}, 10),
			op(1, kvInput{Kind: opAppend, Key: "x", Value: "b"}, 20, kvOutput{Unknown: true}, neverReturned),
			op(2, kvInput{Kind: opGet, Key: "x"}, 30, kvOutput{Found: true, Value: seen}, 40),
		}
		if !porcupine.CheckOperations(kvModel, ops) {
			t.Fatalf("expected linearizable with get=%q", seen)
		}
	}
}

func TestKVModelInventedValueIsIllegal(t *testing.T) {
	// "zzz" was never written by anyone.
	ops := []porcupine.Operation{
		op(0, kvInput{Kind: opPut, Key: "x", Value: "a"}, 0, kvOutput{Found: false}, 10),
		op(1, kvInput{Kind: opGet, Key: "x"}, 20, kvOutput{Found: true, Value: "zzz"}, 30),
	}
	if porcupine.CheckOperations(kvModel, ops) {
		t.Fatal("expected NOT linearizable")
	}
}
