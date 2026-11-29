package contract_test

import (
	"encoding/json"
	"testing"

	stateEngine "vsc-node/modules/state-processing"

	"github.com/stretchr/testify/assert"
)

// NEW-GW-3 contract sibling (fix 11.3b): a POSTING-only call (required_auths
// empty, caller in required_posting_auths) must not move the caller's tokens
// or approve a spender. Before the fix magi_token trusted msg.caller alone.
func TestFix1128_PostingOnlyCannotTransferOrApprove(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "mint", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	posting := func(action, payload string) bool {
		res := ct.Call(stateEngine.TxVscCallContract{
			Caller: ownerAddress,
			Self: stateEngine.TxSelf{TxId: "posting-" + action, BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
				RequiredAuths: []string{}, RequiredPostingAuths: []string{ownerAddress}},
			ContractId: ContractID, Action: action, Payload: json.RawMessage(payload), RcLimit: 10000,
		})
		return res.Success
	}
	assert.False(t, posting("transfer", `{"to":"hive:mallory","amount":"1000"}`), "a posting-only transfer moved the owner's tokens")
	assert.False(t, posting("approve", `{"spender":"hive:mallory","amount":"1000"}`), "a posting-only approve granted an allowance")
	assert.False(t, posting("mint", `{"amount":"5"}`), "a posting-only owner call minted")
	CallContract(t, ct, "balanceOf", []byte(`{"account":"`+ownerAddress+`"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"1000"}`)
	// The same transfer with ACTIVE authority still works.
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:bob","amount":"10"}`), nil, ownerAddress, true, uint(100_000_000), "")
}
