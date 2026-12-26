// A stand-in for the staking contract, for the reward tests only.
//
// pay_reward is reachable only from another contract (it reads msg.caller and
// refuses anything that is not a "contract:" address), and the test harness
// takes msg.caller from the transaction's required auths — a Hive account. So
// the token's own half of the reward cannot be driven from a top-level call at
// all: it needs a real contract-to-contract call, and this is the smallest
// contract that makes one.
//
// It forwards blindly, on purpose. A sound staking contract works out each
// staker's share first; the point here is what the TOKEN does with whatever it
// is asked for, so this asks for exactly what the test says and nothing else.
//
// Build (see readme, "Test"):
//
//	GOWORK=off GOTOOLCHAIN=go1.25.10 tinygo build -gc=custom -scheduler=none \
//	  -panic=trap -no-debug -target=wasm-unknown \
//	  -o test/artifacts/stakingstub.wasm ./stakingstub
package main

import (
	"strings"

	// the custom-GC runtime must be linked in by the main package
	_ "magi_token/runtime"

	"magi_token/sdk"
)

func main() {}

// Ask forwards to the token's pay_reward and answers what it answered.
// Payload: "{token contract id}|{address}|{amount}".
//
//go:wasmexport ask
func Ask(payload *string) *string {
	if payload == nil {
		sdk.Abort("payload required")
	}
	token, rest, ok := strings.Cut(*payload, "|")
	if !ok {
		sdk.Abort("payload must be token|address|amount")
	}
	return sdk.ContractCall(token, "pay_reward", rest, nil)
}
