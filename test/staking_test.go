package contract_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"vsc-node/lib/test_utils"
	ledgerDb "vsc-node/modules/db/vsc/ledger"
	stateEngine "vsc-node/modules/state-processing"

	"github.com/stretchr/testify/assert"
)

// ===================================
// Staking Tests
// ===================================
//
// Model under test: staking LOCKS a balance in place rather than moving it.
// balanceOf keeps reporting everything an account holds; what changes is how
// much of it may leave, and unstaking only unlocks after the configured number
// of blocks has passed.

const (
	maxGas = uint(100_000_000)
	// rewardGas is the ceiling for an accrual payout, which legitimately costs
	// more than the rest: it settles each staker, which means big-integer work
	// on the accumulator plus two state writes per head. Kept separate so the
	// tight ceiling still guards every ordinary operation.
	rewardGas = uint(400_000_000)
	alice     = "hive:alice"
	bob       = "hive:bob"
	carol     = "hive:carol"
	anyone    = "hive:anyone"
	// poolAddr is the reserved address the reward pool is held at. Nothing can
	// spend it but the contract: a caller is always prefixed by the node, so a
	// bare name cannot be one.
	poolAddr = "reward_pool"
)

// stakingSetup inits the token, mints 10000 to the owner and funds alice (1000)
// and bob (500), leaving the owner 8500.
func stakingSetup(t *testing.T) *test_utils.ContractTest {
	ct := SetupContractTest()
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"10000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+alice+`","amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+bob+`","amount":"500"}`), nil, ownerAddress, true, maxGas, "")
	return ct
}

// rewardPeriod is the default rewardPeriodBlocks: what "rateBps per period"
// is measured over, ~1 week at Hive's 3s blocks.
const rewardPeriod = 201600

// fundRC gives an account real RC to spend.
//
// Every account starts with a 10,000 RC free tier that does NOT regenerate in
// this harness, and RC is ledger HBD plus that allowance. A payout over more
// than a handful of stakers costs more than 10,000 RC, and a call that runs out
// does not fail loudly -- it comes back with its gas pinned at exactly the
// cycles it could afford, which reads like a real measurement and is not one.
// Anything measuring a large payout has to fund the payer first.
func fundRC(ct *test_utils.ContractTest, account string) {
	ct.Deposit(account, 10_000_000, ledgerDb.AssetHbd)
}

// callRich makes a call with an RC limit far above the 10,000 CallContract
// hardcodes, for payouts whose true cost is the thing under test.
func callRich(ct *test_utils.ContractTest, action, payload, user string) test_utils.ContractTestCallResult {
	return ct.Call(stateEngine.TxVscCallContract{
		Caller: user,
		Self: stateEngine.TxSelf{
			TxId: "rich-" + action, BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
			RequiredAuths: []string{user}, RequiredPostingAuths: []string{},
		},
		ContractId: ContractID, Action: action,
		Payload: json.RawMessage(payload), RcLimit: 10_000_000,
	})
}

// rewardSetup is stakingSetup with accrual switched on at 10% per period and
// the reward pool funded with 2000, leaving the owner 6500.
//
// Payouts come from the pool and nowhere else, so a reward test that does not
// fund it is only testing that an unfunded pool refuses to pay.
func rewardSetup(t *testing.T) *test_utils.ContractTest {
	ct := stakingSetup(t)
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"2000"}`), nil, ownerAddress, true, maxGas, "")
	return ct
}

// callPosting makes a call carrying POSTING authority only.
func callPosting(ct *test_utils.ContractTest, action, payload, user string) test_utils.ContractTestCallResult {
	return ct.Call(stateEngine.TxVscCallContract{
		Caller: user,
		Self: stateEngine.TxSelf{
			TxId: "posting-" + action, BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
			RequiredAuths: []string{}, RequiredPostingAuths: []string{user},
		},
		ContractId: ContractID, Action: action, Payload: json.RawMessage(payload), RcLimit: 10000,
	})
}

// assertAbort asserts a call failed with a particular message.
//
// decBalance already aborts on an overdraft with "Insufficient balance", so the
// pool's own shortfall checks exist only to say something an operator can act
// on. Without pinning the message, removing those checks changes no test and
// the operator silently gets the worse error -- mutating them away proved
// exactly that.
func assertAbort(t *testing.T, ct *test_utils.ContractTest, action, payload, user, want string) {
	t.Helper()
	res := ct.Call(stateEngine.TxVscCallContract{
		Caller: user,
		Self: stateEngine.TxSelf{
			TxId: "abort-" + action + "-" + want, BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
			RequiredAuths: []string{user}, RequiredPostingAuths: []string{},
		},
		ContractId: ContractID, Action: action, Payload: json.RawMessage(payload), RcLimit: 100000,
	})
	assert.False(t, res.Success, action+" was expected to fail")
	assert.Contains(t, res.ErrMsg, want, action+" failed, but not for the reason under test")
}

// assertPostingRejected asserts a posting-only call failed, and failed FOR THE
// AUTHORITY REASON. Asserting only "it failed" is not enough: an entrypoint that
// checked its payload or its state before the caller's authority would still fail
// here for an unrelated reason, and the test would pass while the key check had
// moved behind something else. Pinning the message keeps the authority check
// first.
func assertPostingRejected(t *testing.T, ct *test_utils.ContractTest, action, payload, user string) {
	t.Helper()
	res := callPosting(ct, action, payload, user)
	assert.False(t, res.Success, "a posting-only call to %s succeeded", action)
	assert.Contains(t, res.ErrMsg, "active authority required",
		"%s rejected a posting-only call, but not because of the key it was signed with", action)
}

// logLines flattens every log a call emitted.
func logLines(res test_utils.ContractTestCallResult) []string {
	out := make([]string, 0, 4)
	for _, v := range res.Logs {
		out = append(out, v.Logs...)
	}
	return out
}

// assertLogged asserts a call emitted exactly this log line.
func assertLogged(t *testing.T, res test_utils.ContractTestCallResult, want string) {
	t.Helper()
	assert.Contains(t, logLines(res), want)
}

func balanceIs(t *testing.T, ct *test_utils.ContractTest, account, amount string) {
	t.Helper()
	CallContract(t, ct, "balanceOf", []byte(`{"account":"`+account+`"}`), nil, anyone, true, maxGas,
		`{"balance":"`+amount+`"}`)
}

// --- Locking ---

// Staking must not move tokens, and must make the staked part unspendable.
func TestStaking_StakeLocksBalanceAgainstTransferAndBurn(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"300"}`), nil, alice, true, maxGas, "")

	// The balance itself is untouched.
	balanceIs(t, ct, alice, "1000")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"300","pending":"0","claimable":"0","locked":"300","available":"700","balance":"1000"`)
	CallContract(t, ct, "totalStaked", []byte(""), nil, anyone, true, maxGas, `{"totalStaked":"300"}`)

	// 700 of the 1000 are free: one unit more may neither move nor burn.
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"701"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"701"}`), nil, alice, false, maxGas, "")

	// Exactly the free part moves.
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"700"}`), nil, alice, true, maxGas, "")
	balanceIs(t, ct, alice, "300")
	balanceIs(t, ct, carol, "700")

	// What is left is all staked, so nothing is spendable.
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"1"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"1"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"300","pending":"0","claimable":"0","locked":"300","available":"0","balance":"300"`)
}

// An allowance holder must not reach staked tokens either.
func TestStaking_TransferFromCannotSpendStakedTokens(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"800"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "approve", []byte(`{"spender":"`+bob+`","amount":"1000"}`), nil, alice, true, maxGas, "")

	// The allowance is 1000 but only 200 are unlocked.
	CallContract(t, ct, "transferFrom", []byte(`{"from":"`+alice+`","to":"`+carol+`","amount":"201"}`), nil, bob, false, maxGas, "")
	CallContract(t, ct, "transferFrom", []byte(`{"from":"`+alice+`","to":"`+carol+`","amount":"200"}`), nil, bob, true, maxGas, "")
	balanceIs(t, ct, alice, "800")
	balanceIs(t, ct, carol, "200")
}

// Staking may not lock the same tokens twice.
func TestStaking_StakeFailsAboveAvailableBalance(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1001"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"600"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"401"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"400"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"1000","pending":"0","claimable":"0","locked":"1000","available":"0","balance":"1000"`)
	// An account with no balance at all cannot stake.
	CallContract(t, ct, "stake", []byte(`{"amount":"1"}`), nil, carol, false, maxGas, "")
}

func TestStaking_StakeRejectsBadAmounts(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(""), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"0"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"-5"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"abc"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1"}`), nil, alice, false, maxGas, "")
}

// Staking moves value, so a posting key must not be able to do any of it.
func TestStaking_PostingAuthorityCannotStake(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")

	// Every one of these payloads SUCCEEDS when signed with active authority, so
	// a rejection here can only be about the key.
	assertPostingRejected(t, ct, "stake", `{"amount":"100"}`, alice)
	assertPostingRejected(t, ct, "unstake", `{"amount":"100"}`, alice)
	assertPostingRejected(t, ct, "claimUnstake", ``, alice)
	assertPostingRejected(t, ct, "distributeRewards", `{}`, ownerAddress)
	assertPostingRejected(t, ct, "setRewardRate", `{"bps":100}`, ownerAddress)
	assertPostingRejected(t, ct, "payRewards", `{"payouts":[{"to":"`+bob+`","amount":"1"}]}`, ownerAddress)
	assertPostingRejected(t, ct, "setUnstakePeriod", `{"blocks":10}`, ownerAddress)

	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"100","pending":"0","claimable":"0","locked":"100","available":"900","balance":"1000"`)
}

// --- Unbonding ---

// Unstaking keeps the amount locked for the configured number of blocks.
func TestStaking_UnstakeWaitsForReleaseBlock(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"300"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")

	// Out of the stake, but still locked: 700 free, not 800.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"200","pending":"100","claimable":"0","locked":"300","available":"700","balance":"1000"`)
	CallContract(t, ct, "totalStaked", []byte(""), nil, anyone, true, maxGas, `{"totalStaked":"200"}`)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"701"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"100","releaseBlock":"28800","claimable":false}],"total":"100","claimable":"0","blockHeight":"0"`)

	// Too early.
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, false, maxGas, "")

	// One block short of the period is still too early.
	ct.IncrementBlocks(28799)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, false, maxGas, "")

	ct.IncrementBlocks(1)
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"100","releaseBlock":"28800","claimable":true}],"total":"100","claimable":"100","blockHeight":"28800"`)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")

	// Claimed: the 100 is spendable again and the queue is empty.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"200","pending":"0","claimable":"0","locked":"200","available":"800","balance":"1000"`)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, false, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"800"}`), nil, alice, true, maxGas, "")
	balanceIs(t, ct, alice, "200")
}

func TestStaking_UnstakeFailsAboveStake(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"300"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"301"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"0"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"300"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1"}`), nil, alice, false, maxGas, "")
}

// A claim releases matured requests and leaves the rest pending.
func TestStaking_ClaimReleasesOnlyMaturedRequests(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":10}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"500"}`), nil, alice, true, maxGas, "")

	CallContract(t, ct, "unstake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "") // release 10
	ct.IncrementBlocks(5)
	CallContract(t, ct, "unstake", []byte(`{"amount":"200"}`), nil, alice, true, maxGas, "") // release 15
	ct.IncrementBlocks(5)                                                                    // height 10

	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"100","releaseBlock":"10","claimable":true},{"amount":"200","releaseBlock":"15","claimable":false}],"total":"300","claimable":"100","blockHeight":"10"`)

	res := CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"100","pending":"200"}}`)
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"200","pending":"200","claimable":"0","locked":"400","available":"600","balance":"1000"`)

	ct.IncrementBlocks(5) // height 15
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"200","pending":"0","claimable":"0","locked":"200","available":"800","balance":"1000"`)
}

// The unbonding queue is bounded, and claiming frees slots again.
func TestStaking_PendingUnstakeQueueIsCapped(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":50}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")
	for i := 0; i < 8; i++ {
		CallContract(t, ct, "unstake", []byte(`{"amount":"10"}`), nil, alice, true, maxGas, "")
	}
	// Ninth request has nowhere to go.
	CallContract(t, ct, "unstake", []byte(`{"amount":"10"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"20","pending":"80","claimable":"0","locked":"100","available":"900","balance":"1000"`)

	ct.IncrementBlocks(50)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"10"}`), nil, alice, true, maxGas, "")
}

// --- Unbonding period ---

func TestStaking_DefaultUnstakePeriod(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0"`)
}

func TestStaking_InitRejectsAnOverlongUnstakePeriod(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init",
		[]byte(`{"name":"Magi Token","symbol":"MAGI","decimals":3,"maxSupply":"1000000000","unstakeBlocks":10512001}`),
		nil, ownerAddress, false, maxGas, "")
	// Nothing was initialized.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, false, maxGas, "")
}

func TestStaking_InitCanSetUnstakePeriod(t *testing.T) {
	ct := SetupContractTest()
	res := CallContract(t, ct, "init",
		[]byte(`{"name":"Magi Token","symbol":"MAGI","decimals":3,"maxSupply":"1000000000","unstakeBlocks":5}`),
		nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakePeriodChanged","attributes":{"by":"hive:tibfox","previousBlocks":"28800","blocks":"5"}}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"5","blockHeight":"0"`)

	// And it is honoured: a request made now matures at block 5.
	CallContract(t, ct, "mint", []byte(`{"amount":"100"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"100"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "claimUnstake", []byte(""), nil, ownerAddress, false, maxGas, "")
	ct.IncrementBlocks(5)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, ownerAddress, true, maxGas, "")
}

func TestStaking_SetUnstakePeriodIsOwnerOnlyAndBounded(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":10}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":10512001}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "setUnstakePeriod", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "setUnstakePeriod", []byte(""), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":"abc"}`), nil, ownerAddress, false, maxGas, "")
	// A decimal string is accepted as well as a number.
	res := CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":"600"}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakePeriodChanged","attributes":{"by":"hive:tibfox","previousBlocks":"28800","blocks":"600"}}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"600","blockHeight":"0"`)
}

// Changing the period must not move a request that is already unbonding.
func TestStaking_PeriodChangeDoesNotMovePendingRequests(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":100}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"50"}`), nil, alice, true, maxGas, "") // release 100

	// 0 blocks: instant unstaking from here on.
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":0}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"50"}`), nil, alice, true, maxGas, "") // release 0

	// Only the second request is claimable; the first keeps its own deadline.
	res := CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"50","pending":"50"}}`)
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"50","releaseBlock":"100","claimable":false}],"total":"50","claimable":"0","blockHeight":"0"`)
}

// --- Reward accrual ---
//
// The payout measures stake x TIME, not stake. Every number below is
//
//	reward = staked * rateBps * blocks / (10000 * rewardPeriodBlocks)
//
// with rewardPeriodBlocks at its default of 201600, so a 1000 bps rate over one
// full period is 10% of the stake.

// A full period at 10% pays 10% of each stake, out of the owner's own balance.
func TestStaking_PaysForBlocksServed(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"500"}`), nil, bob, true, rewardGas, "")

	// Nothing has accrued yet, so there is nothing to pay.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")

	ct.IncrementBlocks(rewardPeriod)

	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:alice","amount":"100"}}`)
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:bob","amount":"50"}}`)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"2","skipped":"0","next":"0","freed":"0","total":"150"}}`)

	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, bob, "550")
	// The owner's balance is untouched by a payout: the pool paid.
	balanceIs(t, ct, ownerAddress, "6500")
	balanceIs(t, ct, poolAddr, "1850")
	// Supply did not change: rewards are a transfer, not a mint.
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"10000"}`)

	// Rewards arrive unlocked and are spendable right away.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"1000","pending":"0","claimable":"0","locked":"1000","available":"100","balance":"1100","payable":"0","accrued":"0"`)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"100"}`), nil, alice, true, maxGas, "")
}

// Missing a payout costs the stakers nothing: accrual does not need anyone to
// call it. Two periods without a payout pay two periods when one finally comes.
//
// This is the first of the three things a snapshot got wrong.
func TestStaking_MissedPayoutsAccrue(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	ct.IncrementBlocks(rewardPeriod * 2)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1200") // two periods, in one call

	// A third period, then two calls: the second finds nothing left to pay.
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1300")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	balanceIs(t, ct, alice, "1300")
}

// A repeated call pays once. The first settles the staker to this block; the
// second has no blocks left to settle, so a retried transaction or a cron that
// fires twice cannot double the payout.
//
// This is what makes the payout safe to retry, and it is why paging can no
// longer pay anyone twice.
func TestStaking_RepeatedPayoutInSameBlockPaysOnce(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")

	// Same block, again and again.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, ownerAddress, "6500")
	balanceIs(t, ct, poolAddr, "1900")
}

// A staker who arrives late earns only the blocks it was there for.
//
// This is the second thing a snapshot got wrong: carol used to collect a whole
// period for one block of stake.
func TestStaking_LateStakerEarnsOnlyItsOwnBlocks(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// Carol joins at the halfway mark with the same stake.
	ct.IncrementBlocks(rewardPeriod / 2)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, carol, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod / 2)

	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100") // a full period
	balanceIs(t, ct, carol, "1050") // half of one
}

// A staker who leaves mid-period keeps the blocks it served, and goes on
// earning while its tokens are locked in the unbonding queue.
//
// This is the third thing a snapshot got wrong: alice used to forfeit the whole
// period by unstaking the day before a payout.
func TestStaking_LeaverKeepsWhatItEarned(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// Half a period in, alice exits in full.
	ct.IncrementBlocks(rewardPeriod / 2)
	CallContract(t, ct, "unstake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// She is still on the books, precisely because she is still owed.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"1",`)

	// The half period she served is hers, and is paid even though her stake is
	// now zero.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1050")

	// The unbonding amount goes on earning until the tokens unlock. 1000 staked
	// over the 28800-block delay is 1000*1000*28800/2016000000 = 14 whole
	// tokens, and it lands when the delay is served, not before.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	ct.IncrementBlocks(28800)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1064")
}

// Changing the rate is never retroactive: blocks already served keep the price
// they were served at.
func TestStaking_RateChangeIsNotRetroactive(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	ct.IncrementBlocks(rewardPeriod) // one period at 10%
	res := CallContract(t, ct, "setRewardRate", []byte(`{"bps":2000}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardRateChanged","attributes":{"by":"hive:tibfox","previousBps":"1000","bps":"2000","periodBlocks":"201600"}}`)
	ct.IncrementBlocks(rewardPeriod) // one period at 20%

	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1300") // 100 at the old rate + 200 at the new one
}

// A rate of 0 stops accrual without touching what is already owed.
func TestStaking_ZeroRateStopsAccrual(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	CallContract(t, ct, "setRewardRate", []byte(`{"bps":0}`), nil, ownerAddress, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod * 5)

	// The period before the stop is still owed; the five after it are not.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")
}

// A stake too small to earn a whole token in one period is not robbed of it:
// the remainder stays in the accrual and carries forward until it is worth
// paying.
func TestStaking_SubTokenAccrualCarriesForward(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"5"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"5"}`), nil, carol, true, rewardGas, "")

	// One period: 5 * 10% = 0.5, which floors to nothing payable.
	ct.IncrementBlocks(rewardPeriod)
	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"1","skipped":"1","next":"0","freed":"0","total":"100"}}`)
	balanceIs(t, ct, carol, "5")

	// It was kept, not dropped: the query shows the accrual behind the zero.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+carol+`"}`), nil, anyone, true, maxGas,
		`{"staked":"5","pending":"0","claimable":"0","locked":"5","available":"0","balance":"5","payable":"0","accrued":"1008000000"`)

	// A second period takes it over the line.
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, carol, "6")
}

// The owner cannot pay itself, so its own stake is skipped.
func TestStaking_DistributeRewardsSkipsOwner(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"1","skipped":"1","next":"0","freed":"0","total":"100"}}`)
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, poolAddr, "1900") // paid alice, earned nothing itself
}

// A payout comes out of the POOL, so what gates it is the pool, not the owner's
// balance -- and an unaffordable payout loses nothing, because the abort rolls
// the settlement back with it.
func TestStaking_PayoutNeedsAFundedPool(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	// The owner holds 8500 free, but the pool is empty.
	balanceIs(t, ct, ownerAddress, "8500")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, rewardGas, "")
	balanceIs(t, ct, alice, "1000")

	// Under-funding it is not enough either: the batch is all or nothing, and
	// it says so rather than reporting a bare overdraft.
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"40"}`), nil, ownerAddress, true, maxGas, "")
	assertAbort(t, ct, "distributeRewards", `{}`, ownerAddress, "Reward pool is short")
	balanceIs(t, ct, alice, "1000")

	// Topping it up makes the same call work -- and pays the FULL period, so
	// the two failed attempts did not consume any of the accrual.
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"60"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, poolAddr, "0")
}

// The owner funds the pool out of its UNLOCKED balance: tokens it has staked
// cannot be committed to the pool as well.
func TestStaking_FundRewardsCannotSpendStakedTokens(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"8500"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")
	balanceIs(t, ct, poolAddr, "0")
}

// Funding and withdrawing, and the logs both leave.
func TestStaking_FundAndDefundRewards(t *testing.T) {
	ct := stakingSetup(t)

	res := CallContract(t, ct, "fundRewards", []byte(`{"amount":"2000"}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"hive:tibfox","to":"reward_pool","amount":"2000"}}`)
	assertLogged(t, res, `{"type":"rewardsFunded","attributes":{"by":"hive:tibfox","amount":"2000","pool":"2000"}}`)
	balanceIs(t, ct, ownerAddress, "6500")
	balanceIs(t, ct, poolAddr, "2000")

	// The pool is a real balance, so the supply still adds up.
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"10000"}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas, "")

	res = CallContract(t, ct, "defundRewards", []byte(`{"amount":"500"}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"rewardsDefunded","attributes":{"by":"hive:tibfox","amount":"500","pool":"1500"}}`)
	balanceIs(t, ct, ownerAddress, "7000")
	balanceIs(t, ct, poolAddr, "1500")
}

// Anyone may top the pool up with a plain transfer: it is an ordinary balance.
func TestStaking_AnyoneCanDonateToThePool(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+poolAddr+`","amount":"250"}`), nil, alice, true, maxGas, "")
	balanceIs(t, ct, poolAddr, "250")
	balanceIs(t, ct, alice, "750")
}

func TestStaking_RewardPoolValidation(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"100"}`), nil, alice, false, maxGas, "") // not owner
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"0"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(""), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"99999"}`), nil, ownerAddress, false, maxGas, "") // over balance

	CallContract(t, ct, "fundRewards", []byte(`{"amount":"100"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "defundRewards", []byte(`{"amount":"100"}`), nil, alice, false, maxGas, "") // not owner
	assertAbort(t, ct, "defundRewards", `{"amount":"101"}`, ownerAddress, "Reward pool is short")
	CallContract(t, ct, "defundRewards", []byte(`{"amount":"0"}`), nil, ownerAddress, false, maxGas, "")
	balanceIs(t, ct, poolAddr, "100")

	// Both require ACTIVE authority, like every other state change.
	assertPostingRejected(t, ct, "fundRewards", `{"amount":"1"}`, ownerAddress)
	assertPostingRejected(t, ct, "defundRewards", `{"amount":"1"}`, ownerAddress)
	balanceIs(t, ct, poolAddr, "100")
}

// payRewards draws on the same pool, so one balance funds both payouts.
func TestStaking_PayRewardsDrawsOnThePool(t *testing.T) {
	ct := stakingSetup(t)
	assertAbort(t, ct, "payRewards", `{"payouts":[{"to":"`+bob+`","amount":"100"}]}`,
		ownerAddress, "Reward pool is short")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"300"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "payRewards", []byte(`{"payouts":[{"to":"`+bob+`","amount":"100"}]}`),
		nil, ownerAddress, true, maxGas, "")
	balanceIs(t, ct, bob, "600")
	balanceIs(t, ct, poolAddr, "200")
	balanceIs(t, ct, ownerAddress, "8200") // untouched by the payout itself
}

func TestStaking_DistributeRewardsValidation(t *testing.T) {
	ct := rewardSetup(t)
	// No stakers yet.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")

	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, alice, false, maxGas, "")                 // not owner
	CallContract(t, ct, "distributeRewards", []byte(""), nil, ownerAddress, false, maxGas, "")            // no payload
	CallContract(t, ct, "distributeRewards", []byte(`{"start":1}`), nil, ownerAddress, false, maxGas, "") // past the end

	// A count over the page cap is REFUSED, not quietly trimmed: an operator who
	// asked for 500 and silently got 100 would believe the sweep had finished.
	// Refusing it also means start+count can never overflow.
	assertAbort(t, ct, "distributeRewards", `{"count":18446744073709551615}`, ownerAddress,
		"Count exceeds the maximum page size of 100")
	assertAbort(t, ct, "distributeRewards", `{"count":101}`, ownerAddress,
		"Count exceeds the maximum page size of 100")
	balanceIs(t, ct, alice, "1000")

	// At the cap, and by default, the page pays.
	CallContract(t, ct, "distributeRewards", []byte(`{"count":100}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")
}

// The default page is bounded, so a set larger than one page needs sweeping --
// and the log says where to resume.
//
// The cap exists so a payout can always be dry-run: the node caps rc_limit at
// 100,000 on simulateContractCalls, and at a measured 806 RC per staker for a
// 59-character EVM DID, 100 stakers is the largest page that still simulates.
func TestStaking_PayoutPagesAndReportsWhereToResume(t *testing.T) {
	const funder = "hive:funder"
	const stakers = 120 // deliberately more than one page

	ct := SetupContractTest()
	fundRC(ct, ownerAddress)
	fundRC(ct, funder)
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
	callRich(ct, "mint", `{"amount":"1000000"}`, ownerAddress)
	callRich(ct, "setRewardRate", `{"bps":1000}`, ownerAddress)
	callRich(ct, "fundRewards", `{"amount":"100000"}`, ownerAddress)
	callRich(ct, "transfer", `{"to":"`+funder+`","amount":"500000"}`, ownerAddress)
	for i := 0; i < stakers; i++ {
		account := fmt.Sprintf("hive:staker%03d", i)
		callRich(ct, "transfer", `{"to":"`+account+`","amount":"1000"}`, funder)
		if r := callRich(ct, "stake", `{"amount":"1000"}`, account); !r.Success {
			t.Fatalf("stake %d failed: %s", i, r.ErrMsg)
		}
	}
	ct.IncrementBlocks(rewardPeriod)

	// An unpaged call covers exactly one page and says where to resume.
	res := callRich(ct, "distributeRewards", `{}`, ownerAddress)
	assert.True(t, res.Success, "page 1 failed: "+res.ErrMsg)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"100","skipped":"0","next":"100","freed":"0","total":"10000"}}`)

	// Resume where it said, and the sweep completes: next 0 means done.
	res = callRich(ct, "distributeRewards", `{"start":100}`, ownerAddress)
	assert.True(t, res.Success, "page 2 failed: "+res.ErrMsg)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"100","paid":"20","skipped":"0","next":"0","freed":"0","total":"2000"}}`)

	// Every staker was paid exactly once, first page and last.
	balanceIs(t, ct, "hive:staker000", "1100")
	balanceIs(t, ct, "hive:staker099", "1100")
	balanceIs(t, ct, "hive:staker100", "1100")
	balanceIs(t, ct, "hive:staker119", "1100")

	// And a third sweep finds nothing left.
	assertAbort(t, ct, "distributeRewards", `{}`, ownerAddress, "No rewards to distribute")
}

func TestStaking_SetRewardRateIsOwnerOnlyAndBounded(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, alice, false, rewardGas, "")         // not owner
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":10001}`), nil, ownerAddress, false, rewardGas, "") // over 100%
	CallContract(t, ct, "setRewardRate", []byte(""), nil, ownerAddress, false, rewardGas, "")

	CallContract(t, ct, "setRewardRate", []byte(`{"bps":10000}`), nil, ownerAddress, true, rewardGas, "") // 100% is allowed
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0","rateBps":"10000","rewardPeriodBlocks":"201600"`)
}

// init can set the rate and the period, and the period can never change after.
func TestStaking_InitCanSetRewardRateAndPeriod(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init",
		[]byte(`{"name":"Test","symbol":"TST","decimals":3,"maxSupply":"1000000","rewardBps":500,"rewardPeriodBlocks":1000}`),
		nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0","rateBps":"500","rewardPeriodBlocks":"1000"`)

	// 5% of 1000 over a 1000-block period.
	CallContract(t, ct, "mint", []byte(`{"amount":"10000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+alice+`","amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(1000)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1050")

	// Changing the rate is allowed; the period has no setter at all.
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "setRewardPeriod", []byte(`{"blocks":5}`), nil, ownerAddress, false, maxGas, "")
}

func TestStaking_InitRejectsABadRate(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init",
		[]byte(`{"name":"T","symbol":"T","decimals":3,"maxSupply":"1000","rewardBps":10001}`),
		nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "init",
		[]byte(`{"name":"T","symbol":"T","decimals":3,"maxSupply":"1000","rewardPeriodBlocks":105120001}`),
		nil, ownerAddress, false, maxGas, "")
}

// start/count page the staker list.
//
// A paged run can still MISS a staker, because leaving reorders the array -- but
// a missed staker only waits: their accrual is untouched and the next run pays
// it. Being paid twice is no longer possible.
func TestStaking_DistributeRewardsPaging(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"200"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"500"}`), nil, bob, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"200"}`), nil, carol, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1700","stakers":"3","unstakeBlocks":"28800","blockHeight":"0"`)
	ct.IncrementBlocks(rewardPeriod)

	// First page: alice and bob only. The window ends at index 2 of 3 stakers,
	// so next names where the sweep must resume.
	res := CallContract(t, ct, "distributeRewards", []byte(`{"count":2}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"2","skipped":"0","next":"2","freed":"0","total":"150"}}`)
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, bob, "550")
	balanceIs(t, ct, carol, "200")

	// Second page: carol.
	res = CallContract(t, ct, "distributeRewards", []byte(`{"start":2,"count":2}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"2","paid":"1","skipped":"0","next":"0","freed":"0","total":"20"}}`)
	balanceIs(t, ct, carol, "220")
	balanceIs(t, ct, alice, "1100")
}

// The defect the snapshot had: a staker paid on page 1 who then left and
// re-staked landed in page 2's range and was paid a SECOND time, while the
// staker swapped into its old slot was never paid at all. Any staker could do
// it to themselves just by watching page 1 land.
//
// Accrual closes it twice over:
//
//   - A payment settles the account, so a second visit in the same block finds
//     nothing owed. Being paid twice is not possible however the array moves.
//   - Leaving no longer reorders the array at all, because a leaver stays in the
//     set while it is still owed. The swap that stranded p5 does not happen.
//
// An account can still be missed by a paged run if a PRUNE reorders the array
// between pages, but a missed account only waits: its accrual is untouched.
func TestStaking_PagingCannotPayTwice(t *testing.T) {
	const funder = "hive:racefunder"
	ct := SetupContractTest()
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"100000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"20000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+funder+`","amount":"50000"}`), nil, ownerAddress, true, maxGas, "")

	names := make([]string, 0, 6)
	for i := 0; i < 6; i++ {
		a := fmt.Sprintf("hive:p%d", i)
		names = append(names, a)
		// 2000 each: 1000 staked, 1000 free so a re-stake is possible.
		CallContract(t, ct, "transfer", []byte(`{"to":"`+a+`","amount":"2000"}`), nil, funder, true, maxGas, "")
		CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, a, true, rewardGas, "")
	}
	ct.IncrementBlocks(rewardPeriod)

	// Page 1 pays slots 0,1,2.
	CallContract(t, ct, "distributeRewards", []byte(`{"start":0,"count":3}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, names[0], "2100")
	balanceIs(t, ct, names[5], "2000")

	// p0 exits in full and comes straight back -- the move that used to earn it a
	// second payment.
	CallContract(t, ct, "unstake", []byte(`{"amount":"1000"}`), nil, names[0], true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, names[0], true, rewardGas, "")

	// Page 2 pays slots 3,4,5. p0 is still in slot 0 and is not revisited; even
	// if it were, page 1 settled it.
	CallContract(t, ct, "distributeRewards", []byte(`{"start":3,"count":3}`), nil, ownerAddress, true, rewardGas, "")

	// Every staker paid exactly one period, nobody twice, nobody stranded.
	for _, a := range names {
		balanceIs(t, ct, a, "2100")
	}

	// And a third run finds nothing owed: the whole set is settled to this block.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, rewardGas, "")
}

// Unstaking does not disturb the rest of the reward set. A leaver stays on the
// books while it is still owed, and is pruned once it is square.
func TestStaking_StakerIndexSurvivesLeavers(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"200"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"500"}`), nil, bob, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"200"}`), nil, carol, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)

	// bob leaves entirely but is still owed, so he is still counted.
	CallContract(t, ct, "unstake", []byte(`{"amount":"500"}`), nil, bob, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1200","stakers":"3",`)

	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"3","skipped":"0","next":"0","freed":"0","total":"170"}}`)
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, carol, "220")
	balanceIs(t, ct, bob, "550") // the period he served, even though he left

	// Once his delay is served, the payout completes his exit FOR him: he never
	// claims, and still ends up square and out of the set.
	ct.IncrementBlocks(28800)
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:bob","amount":"500","pending":"0"}}`)
	// 14 + 2 for the two still staked, 7 for bob's unbonding window.
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"3","skipped":"0","next":"0","freed":"1","total":"23"}}`)
	balanceIs(t, ct, alice, "1114")
	balanceIs(t, ct, carol, "222")
	balanceIs(t, ct, bob, "557")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1200","stakers":"2",`)

	// There is nothing left for him to claim.
	assertAbort(t, ct, "claimUnstake", "", bob, "No pending unstakes")

	// Re-staking puts him back in.
	CallContract(t, ct, "stake", []byte(`{"amount":"500"}`), nil, bob, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1700","stakers":"3",`)
}

// --- Reward distribution by explicit list ---

func TestStaking_PayRewardsPaysTheGivenList(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"500"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, maxGas, "")

	res := CallContract(t, ct, "payRewards",
		[]byte(`{"payouts":[{"to":"`+alice+`","amount":"25"},{"to":"`+bob+`","amount":"75"},{"to":"`+carol+`","amount":"1"}]}`),
		nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:alice","amount":"25"}}`)
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:carol","amount":"1"}}`)
	assertLogged(t, res, `{"type":"rewardsPaid","attributes":{"by":"hive:tibfox","paid":"3","total":"101"}}`)

	balanceIs(t, ct, alice, "1025")
	balanceIs(t, ct, bob, "575")
	balanceIs(t, ct, carol, "1")
	balanceIs(t, ct, ownerAddress, "8000") // funded 500, untouched by the payout
	balanceIs(t, ct, poolAddr, "399")
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"10000"}`)
}

func TestStaking_PayRewardsValidation(t *testing.T) {
	ct := stakingSetup(t)
	bad := func(payload string) {
		CallContract(t, ct, "payRewards", []byte(payload), nil, ownerAddress, false, maxGas, "")
	}
	// Not the owner.
	CallContract(t, ct, "payRewards", []byte(`{"payouts":[{"to":"`+bob+`","amount":"1"}]}`), nil, alice, false, maxGas, "")
	bad(``)
	bad(`{}`)
	bad(`{"payouts":[]}`)
	bad(`{"payouts":[{"to":"","amount":"1"}]}`)
	bad(`{"payouts":[{"to":"` + bob + `","amount":"0"}]}`)
	bad(`{"payouts":[{"to":"` + bob + `"}]}`)
	bad(`{"payouts":[{"to":"hive:pipe|injection","amount":"1"}]}`)
	bad(`{"payouts":[{"to":"` + ownerAddress + `","amount":"1"}]}`) // paying yourself
	// More than the owner's balance: the whole batch is refused.
	bad(`{"payouts":[{"to":"` + alice + `","amount":"8500"},{"to":"` + bob + `","amount":"1"}]}`)
	balanceIs(t, ct, ownerAddress, "8500")
	balanceIs(t, ct, alice, "1000")

	// The owner's own stake is not spendable here either.
	CallContract(t, ct, "stake", []byte(`{"amount":"8500"}`), nil, ownerAddress, true, maxGas, "")
	bad(`{"payouts":[{"to":"` + alice + `","amount":"1"}]}`)
}

// Staking again while an earlier amount is still unbonding: the pending amount
// keeps counting against what can be staked, and the account rejoins the
// reward set.
func TestStaking_RestakeWhileUnbonding(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"400"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"400"}`), nil, alice, true, maxGas, "")
	// Still counted: a leaver stays in the set while it is owed anything, and
	// with no rate set here it is owed nothing, so what keeps it in is the
	// unbonding entry.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"1",`)

	CallContract(t, ct, "stake", []byte(`{"amount":"600"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"600","pending":"400","claimable":"0","locked":"1000","available":"0","balance":"1000"`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"600","stakers":"1",`)

	// 600 staked + 400 unbonding is the whole balance: nothing left to lock.
	CallContract(t, ct, "stake", []byte(`{"amount":"1"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"1"}`), nil, alice, false, maxGas, "")
}

// What a realistic distribution actually costs, measured with enough RC behind
// it to finish. This is the figure that decides whether a set needs paging.
func TestStaking_DistributeRewardsToManyStakers(t *testing.T) {
	const funder = "hive:funder"
	const stakers = 25

	ct := SetupContractTest()
	fundRC(ct, ownerAddress)
	fundRC(ct, funder)
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"100000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"20000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+funder+`","amount":"50000"}`), nil, ownerAddress, true, maxGas, "")

	for i := 0; i < stakers; i++ {
		account := fmt.Sprintf("hive:staker%02d", i)
		CallContract(t, ct, "transfer", []byte(`{"to":"`+account+`","amount":"1000"}`), nil, funder, true, maxGas, "")
		CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, account, true, rewardGas, "")
	}
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"25000","stakers":"25",`)
	ct.IncrementBlocks(rewardPeriod)

	res := callRich(ct, "distributeRewards", `{}`, ownerAddress)
	assert.True(t, res.Success, "payout failed: "+res.ErrMsg)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"25","skipped":"0","next":"0","freed":"0","total":"2500"}}`)
	t.Logf("distributeRewards over %d stakers: %d gas, %d RC (%d RC per staker)",
		stakers, res.GasUsed, res.RcUsed, int(res.RcUsed)/stakers)

	balanceIs(t, ct, "hive:staker00", "1100")
	balanceIs(t, ct, "hive:staker24", "1100")
	balanceIs(t, ct, poolAddr, "17500")
}

// --- Pause ---

func TestStaking_PauseStopsStakingActions(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"50"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "pause", []byte(""), nil, ownerAddress, true, maxGas, "")

	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"50"}`), nil, alice, false, maxGas, "")
	ct.IncrementBlocks(28800)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, false, maxGas, "")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "payRewards", []byte(`{"payouts":[{"to":"`+bob+`","amount":"1"}]}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "defundRewards", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")

	// Reads keep working while paused.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"50","pending":"50","claimable":"50","locked":"100","available":"900","balance":"1000"`)

	CallContract(t, ct, "unpause", []byte(""), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")
}

// --- Logs ---

// Every staking action must leave a log an indexer can follow.
func TestStaking_EventsAreEmitted(t *testing.T) {
	ct := stakingSetup(t)

	res := CallContract(t, ct, "stake", []byte(`{"amount":"300"}`), nil, alice, true, maxGas, "")
	assertLogged(t, res, `{"type":"staked","attributes":{"account":"hive:alice","amount":"300","staked":"300","totalStaked":"300"}}`)

	res = CallContract(t, ct, "stake", []byte(`{"amount":"200"}`), nil, bob, true, maxGas, "")
	assertLogged(t, res, `{"type":"staked","attributes":{"account":"hive:bob","amount":"200","staked":"200","totalStaked":"500"}}`)

	res = CallContract(t, ct, "unstake", []byte(`{"amount":"100"}`), nil, alice, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakeRequested","attributes":{"account":"hive:alice","amount":"100","releaseBlock":"28800","unstakeBlocks":"28800","staked":"200","totalStaked":"400"}}`)

	ct.IncrementBlocks(28800)
	res = CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, maxGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"100","pending":"0"}}`)
}

// --- Not initialized ---

func TestStaking_ActionsRequireInit(t *testing.T) {
	ct := SetupContractTest()
	for _, action := range []string{"stake", "unstake", "claimUnstake", "distributeRewards", "payRewards",
		"setUnstakePeriod", "setRewardRate", "fundRewards", "defundRewards",
		"stakeOf", "pendingUnstakes", "totalStaked", "stakingInfo"} {
		CallContract(t, ct, action, []byte(`{"amount":"1","bps":1,"blocks":1,"account":"`+alice+`"}`), nil, ownerAddress, false, maxGas, "")
	}
}

// --- Intercontract callers: NOT COVERED ---
//
// sdk.callerIsActive passes any caller prefixed "contract:" without looking at
// required_auths: a contract holds no Hive keys, and the authority of whoever
// started the call chain was already checked by the contract doing the calling.
// For this token that means another contract can stake, unstake and claim the
// balance held at its OWN address, which is intended (a vault or DEX holding
// these tokens can stake them) but is NOT exercised here.
//
// It cannot be driven from this harness. A top-level call bills RC to the
// caller (rcPayer := caller in contract_test_utils.go), the 10,000 RC free tier
// is given only to "hive:" accounts, and ct.Deposit does not credit a
// "contract:" address, so such a call dies on "minimum RC requirement is not
// met" before it reaches the contract. The sdk package has no native build
// either -- its host functions are bodiless declarations -- so the predicate
// cannot be unit-tested off-wasm as things stand.
//
// Closing this properly means compiling a second, calling contract to wasm and
// registering it with ct.RegisterContract, so the call arrives the way the node
// delivers it. Worth doing before anything is built that calls stake from
// another contract.

// --- Cost ---

// What the two reward payouts cost, per recipient, so a regression in the
// per-recipient cost is visible instead of being discovered on mainnet.
//
// Both are linear in the number of recipients. Measured by this test:
//
//	distributeRewards  RC ~= 262 + 462*stakers   (2572 at 5, 9504 at 20)
//	payRewards         RC ~= 181 + 150*rows      ( 931 at 5, 3186 at 20)
//
// distributeRewards is the dearer of the two by a factor of three. It settles
// each staker -- reading the accrual record, the stake and the unbonding queue,
// doing big-integer work against the accumulator and writing the record back --
// where payRewards is handed the receiver and the amount in the payload and
// only moves tokens.
//
// Accrual cost about 2.4x the snapshot it replaced (~190 RC a head). Packing
// the state smaller and merging the two accrual keys into one each moved it
// under 1%, and only ~16% of it tracks the magnitude of the numbers, so what is
// left is intrinsic. Paging and RC are the levers, not micro-optimisation.
//
// MEASURE THESE WITH A FUNDED PAYER. A call that exhausts its RC comes back
// with its gas pinned at exactly the cycles it could afford, which looks like a
// clean measurement; every figure above 300 RC a head in this file was once
// wrong for that reason. fundRC exists to stop it happening again.
//
// These figures move with the LENGTH OF THE ADDRESSES: cost is dominated by
// state bytes written, so a set of long "did:" or "0x..." holders costs more
// per head than the short "hive:" names used here. Treat the numbers as the
// shape of the cost, not a quote. The ceilings below carry headroom for that.
func TestStaking_RewardPayoutRcCost(t *testing.T) {
	const (
		small = 5
		large = 20
	)

	distribute := func(stakers int) test_utils.ContractTestCallResult {
		ct := SetupContractTest()
		fundRC(ct, ownerAddress)
		CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
		CallContract(t, ct, "mint", []byte(`{"amount":"100000"}`), nil, ownerAddress, true, maxGas, "")
		// Fund from a separate account: the harness gives each account a 10,000 RC
		// free tier that does NOT regenerate, so paying for setup out of the
		// owner's RC is what makes a large distribution look unaffordable.
		const funder = "hive:costfunder"
		fundRC(ct, funder)
		CallContract(t, ct, "fundRewards", []byte(`{"amount":"20000"}`), nil, ownerAddress, true, maxGas, "")
		CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, maxGas, "")
		CallContract(t, ct, "transfer", []byte(`{"to":"`+funder+`","amount":"50000"}`), nil, ownerAddress, true, maxGas, "")
		for i := 0; i < stakers; i++ {
			account := fmt.Sprintf("hive:coststaker%02d", i)
			CallContract(t, ct, "transfer", []byte(`{"to":"`+account+`","amount":"1000"}`), nil, funder, true, maxGas, "")
			CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, account, true, maxGas, "")
		}
		ct.IncrementBlocks(rewardPeriod)
		return ct.Call(stateEngine.TxVscCallContract{
			Caller: ownerAddress,
			Self: stateEngine.TxSelf{
				TxId: "cost-dist", BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
				RequiredAuths: []string{ownerAddress}, RequiredPostingAuths: []string{},
			},
			ContractId: ContractID, Action: "distributeRewards",
			Payload: json.RawMessage(`{}`), RcLimit: 10_000_000,
		})
	}

	pay := func(rows int) test_utils.ContractTestCallResult {
		ct := SetupContractTest()
		fundRC(ct, ownerAddress)
		CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, maxGas, "")
		CallContract(t, ct, "mint", []byte(`{"amount":"100000"}`), nil, ownerAddress, true, maxGas, "")
		CallContract(t, ct, "fundRewards", []byte(`{"amount":"50000"}`), nil, ownerAddress, true, maxGas, "")
		payload := `{"payouts":[`
		for i := 0; i < rows; i++ {
			if i > 0 {
				payload += ","
			}
			payload += fmt.Sprintf(`{"to":"hive:costrcpt%02d","amount":"100"}`, i)
		}
		payload += `]}`
		return ct.Call(stateEngine.TxVscCallContract{
			Caller: ownerAddress,
			Self: stateEngine.TxSelf{
				TxId: "cost-pay", BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
				RequiredAuths: []string{ownerAddress}, RequiredPostingAuths: []string{},
			},
			ContractId: ContractID, Action: "payRewards",
			Payload: json.RawMessage(payload), RcLimit: 10_000_000,
		})
	}

	for _, c := range []struct {
		name       string
		run        func(int) test_utils.ContractTestCallResult
		maxPerUnit int
	}{
		{"distributeRewards", distribute, 600},
		{"payRewards", pay, 170},
	} {
		lo := c.run(small)
		hi := c.run(large)
		assert.True(t, lo.Success, c.name+" failed at "+fmt.Sprint(small)+": "+lo.ErrMsg)
		assert.True(t, hi.Success, c.name+" failed at "+fmt.Sprint(large)+": "+hi.ErrMsg)

		// Marginal cost between two points, which is the figure that matters for
		// sizing a batch: an average over a fixed cost flatters a small batch.
		perUnit := (int(hi.RcUsed) - int(lo.RcUsed)) / (large - small)
		fixed := int(lo.RcUsed) - perUnit*small
		t.Logf("%s: %d RC at %d, %d RC at %d => %d RC per recipient, %d RC fixed",
			c.name, lo.RcUsed, small, hi.RcUsed, large, perUnit, fixed)

		assert.LessOrEqual(t, perUnit, c.maxPerUnit,
			c.name+" got more expensive per recipient")
		assert.Positive(t, perUnit, c.name+" per-recipient cost should be positive")
	}
}

// --- Accrual: the cases the first pass missed ---

// claimUnstake has to SETTLE before it drops matured entries, because a matured
// entry still carries the reward for its delay and settling is what moves that
// into the account. Drop the entry first and the reward goes with it.
//
// Every other test pays out before claiming, so none of them would notice.
// Here alice claims first, and the total she ends up with has to be the same.
func TestStaking_ClaimingBeforeAPayoutKeepsTheUnbondingReward(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// Half a period served, then exit.
	ct.IncrementBlocks(rewardPeriod / 2)
	CallContract(t, ct, "unstake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// Claim the moment it matures -- before any payout has run.
	ct.IncrementBlocks(28800)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[],"total":"0","claimable":"0"`)

	// 50 for the half period + 14 for the unbonding window = 64. Settling after
	// the entry was dropped would pay 50.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1064")
}

// A pending unbonding entry keeps the rate it was priced at. Raising the rate
// afterwards must not re-price an exit that was already decided.
func TestStaking_RateChangeDoesNotRepriceAPendingExit(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	// Exit at once, so the only thing owed is the unbonding window itself.
	CallContract(t, ct, "unstake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")

	// Ten times the rate, after the exit was requested.
	CallContract(t, ct, "setRewardRate", []byte(`{"bps":10000}`), nil, ownerAddress, true, rewardGas, "")
	ct.IncrementBlocks(28800)

	// 1000 * 1000 * 28800 / 2016000000 = 14, at the OLD rate. At the new one it
	// would be ten times that.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1014")
}

// The former owner is paid the backlog it earned while it held the contract.
//
// The owner's own stake accrues but is never paid, because it cannot pay
// itself. That is only defensible if the accrual survives a change of owner --
// otherwise owning the contract quietly forfeits your stake's rewards.
func TestStaking_FormerOwnerIsPaidItsBacklog(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, rewardGas, "")

	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")
	balanceIs(t, ct, ownerAddress, "6500") // skipped: it cannot pay itself

	// Hand the contract to alice. tibfox is now an ordinary staker.
	CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"`+alice+`"}`), nil, ownerAddress, true, maxGas, "")
	ct.IncrementBlocks(rewardPeriod)

	// alice is the owner now, so she is the one skipped; tibfox collects BOTH
	// periods, the one it was skipped for included.
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, alice, true, rewardGas, "")
	balanceIs(t, ct, ownerAddress, "6700") // 2 periods x 100
	balanceIs(t, ct, alice, "1100")        // unchanged: now the owner
}

// Dust below one token survives being pruned from the staker set, and a
// returning staker picks up where it left off.
func TestStaking_DustSurvivesPruningAndAReturn(t *testing.T) {
	ct := rewardSetup(t)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"5"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"5"}`), nil, carol, true, rewardGas, "")

	// One period on a stake of 5 at 10% is half a token: nothing payable.
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "unstake", []byte(`{"amount":"5"}`), nil, carol, true, rewardGas, "")
	ct.IncrementBlocks(28800)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, carol, true, rewardGas, "")

	// Square enough to be dropped from the set -- but the dust is kept.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0",`)
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+carol+`"}`), nil, anyone, true, maxGas,
		`{"staked":"0","pending":"0","claimable":"0","locked":"0","available":"5","balance":"5","payable":"0","accrued":"1152000000"`)

	// Coming back, one more period takes the carried dust over the line. From a
	// clean slate this would still be under a whole token.
	CallContract(t, ct, "stake", []byte(`{"amount":"5"}`), nil, carol, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, carol, "6")
}

// A rate without a period falls back to the default period.
func TestStaking_InitRateWithoutPeriodUsesTheDefault(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init",
		[]byte(`{"name":"T","symbol":"T","decimals":3,"maxSupply":"1000000","rewardBps":1000}`),
		nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0","rateBps":"1000","rewardPeriodBlocks":"201600","rewardPool":"0"}`)
}

// Accrual at the scale the token actually allows.
//
// The accrual numerator is stake x bps x blocks, so a large stake produces a
// number far bigger than any balance -- a 10^30 stake over one period carries a
// numerator near 10^41. It is held as decimal text inside a ":"-delimited
// record, so this is where a truncation or an encoding slip would show up.
func TestStaking_AccrualAtBigNumberScale(t *testing.T) {
	const (
		stake  = "1000000000000000000000000000000" // 10^30
		reward = "100000000000000000000000000000"  // 10% of it
		minted = "2000000000000000000000000000000" // 2 x 10^30
		after  = "1100000000000000000000000000000" // stake + reward
	)
	ct := SetupContractTest()
	CallContract(t, ct, "init",
		[]byte(`{"name":"T","symbol":"T","decimals":3,"maxSupply":"100000000000000000000000000000000000","rewardBps":1000}`),
		nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"`+minted+`"}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+alice+`","amount":"`+stake+`"}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"`+reward+`"}`), nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"`+stake+`"}`), nil, alice, true, rewardGas, "")

	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")

	balanceIs(t, ct, alice, after)
	balanceIs(t, ct, poolAddr, "0")
	// Rewards are a transfer, so the supply is still exactly what was minted.
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"`+minted+`"}`)
}

// An absent bps must NOT read as an explicit 0.
//
// 0 is a legitimate rate -- it stops accrual -- so it cannot also stand for "no
// value supplied". Before this was pinned, `setRewardRate {}` returned success
// with the rate silently switched off, and because a rate change is deliberately
// not retroactive, the periods served in the meantime could never be paid back.
// The field name is the live hazard: init takes "rewardBps", stakingInfo reports
// "rateBps", and this entrypoint takes "bps", so an owner copying the name out
// of a query response hits exactly this path.
func TestStaking_SetRewardRateRequiresAnExplicitBps(t *testing.T) {
	ct := rewardSetup(t)
	for _, payload := range []string{`{}`, `null`, `{"bps":null}`, `{"rateBps":2000}`, `{"rewardBps":2000}`} {
		assertAbort(t, ct, "setRewardRate", payload, ownerAddress, "Bps required")
	}
	// The rate is untouched by every one of them.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0","rateBps":"1000","rewardPeriodBlocks":"201600","rewardPool":"2000"}`)

	// An EXPLICIT zero is still accepted: switching accrual off is a real
	// operation, and that is the whole reason absence needs its own flag.
	res := CallContract(t, ct, "setRewardRate", []byte(`{"bps":0}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"rewardRateChanged","attributes":{"by":"hive:tibfox","previousBps":"1000","bps":"0","periodBlocks":"201600"}}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800","blockHeight":"0","rateBps":"0","rewardPeriodBlocks":"201600","rewardPool":"2000"}`)
}

// The misspelling in full: a whole period must not be silently unpaid.
func TestStaking_AMisnamedRateFieldCannotSilentlyStopAccrual(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1100")

	// The owner means to RAISE the rate, using the name stakingInfo reports.
	assertAbort(t, ct, "setRewardRate", `{"rateBps":2000}`, ownerAddress, "Bps required")

	// The rate still stands, so the next period pays as before rather than
	// nothing at all.
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1200")
}

// callTolerant makes a call and returns the result without asserting either way,
// for a sequence where "nothing payable yet" is an expected outcome.
func callTolerant(ct *test_utils.ContractTest, action, payload, user string) test_utils.ContractTestCallResult {
	return ct.Call(stateEngine.TxVscCallContract{
		Caller: user,
		Self: stateEngine.TxSelf{
			TxId: "tol-" + action, BlockId: "block1", Timestamp: "2025-09-03T00:00:00",
			RequiredAuths: []string{user}, RequiredPostingAuths: []string{},
		},
		ContractId: ContractID, Action: action,
		Payload: json.RawMessage(payload), RcLimit: 10_000_000,
	})
}

// The carried remainder must survive a payout, not just precede one.
//
// settleAndTake subtracts only what it actually paid (acr -= paid*denom) so the
// sub-token fraction rolls forward. Both earlier dust tests exercise dust that
// has NOT yet been paid, and the discard only shows up once paid != 0 -- so
// replacing that subtraction with `acr = 0` left the whole suite green while
// quietly skimming every staker. A stake of 7 at 1000 bps earns 0.7 tokens a
// period, so the exact cumulative payout is floor(0.7k): anything that drops the
// remainder converges to 0 instead, a 25%+ systematic shortfall.
func TestStaking_RemainderSurvivesAPayout(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)
	CallContract(t, ct, "stake", []byte(`{"amount":"7"}`), nil, alice, true, rewardGas, "")

	for k := 1; k <= 12; k++ {
		ct.IncrementBlocks(rewardPeriod)
		// Most periods have nothing whole to pay; that is the point.
		callTolerant(ct, "distributeRewards", `{}`, ownerAddress)

		// 7 staked x 1000 bps = 0.7 tokens per period, so after k periods the
		// staker must hold exactly 1000 + floor(0.7k).
		want := 1000 + (7*k)/10
		balanceIs(t, ct, alice, strconv.Itoa(want))
	}
}

// Claiming ONE matured entry while another is still pending must not drop the
// account from the staker index.
//
// claimUnstake deletes matured entries before it prunes, so pruneStaker's
// "nothing unbonding" guard is the only thing holding the account on the books
// at that moment -- and distributeRewards finds stakers only by walking the
// index. No other test ever claims with a second entry pending, so deleting that
// guard stranded the pending exit's entire reward with the suite still green.
func TestStaking_PartialClaimKeepsTheAccountOnTheBooks(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)

	// Two exits with very different delays, so one matures long before the other.
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":10}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":100000}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"999"}`), nil, alice, true, rewardGas, "")

	// Claim only the short one. The long one is still pending.
	ct.IncrementBlocks(10)
	res := CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"1","pending":"999"}}`)

	// Still on the books, precisely because an exit is still owed.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"1",`)

	// When the long exit matures, its whole reward is still reachable:
	// 999 x 1000 bps x 100000 blocks / 2016000000 = 49 whole tokens.
	ct.IncrementBlocks(100000)
	CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	balanceIs(t, ct, alice, "1049")
}

// --- Auto-release of matured exits ---

// A parked row cleans itself up on the next payout.
//
// This is the griefing case: stake one token, unstake it, never claim. The row
// used to be unprunable forever (pruneStaker keeps anything with an unbonding
// entry), so every future payout walked it at ~321 RC, bought for two
// transactions. The payout now completes the matured exit, which lifts the lock
// and lets the row go.
func TestStaking_PayoutCleansUpAParkedExit(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)

	// A real staker, plus a griefer who parks a row and walks away.
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"1"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1"}`), nil, carol, true, rewardGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1"}`), nil, carol, true, rewardGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1000","stakers":"2",`)

	// Once the delay is served, the next payout finishes carol's exit for her.
	ct.IncrementBlocks(28800)
	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:carol","amount":"1","pending":"0"}}`)

	// The row is gone: alice is the only staker left, and carol's tokens are
	// unlocked without her ever claiming.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"1000","stakers":"1",`)
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+carol+`"}`), nil, anyone, true, maxGas,
		`{"staked":"0","pending":"0","claimable":"0","locked":"0","available":"1","balance":"1"`)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+bob+`","amount":"1"}`), nil, carol, true, maxGas, "")
}

// A page that only frees exits, owing nothing, must still succeed.
//
// A parked row's reward is far below one token, so the payout pays nothing for
// it. Aborting on a zero total would roll the cleanup back and leave the row in
// place -- which is precisely the case the cleanup exists for.
func TestStaking_PayoutSucceedsWhenItOnlyFreesExits(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"1"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"1"}`), nil, carol, true, rewardGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1"}`), nil, carol, true, rewardGas, "")
	ct.IncrementBlocks(28800)

	// Nothing whole is payable: one token at 10% for one unbonding window is a
	// tiny fraction. The call still succeeds, and reports what it freed.
	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"0","skipped":"1","next":"0","freed":"1","total":"0"}}`)
	// The pool was not touched, because nothing was owed.
	balanceIs(t, ct, poolAddr, "2000")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0",`)

	// And with the row gone there is genuinely nothing left to do.
	assertAbort(t, ct, "distributeRewards", `{}`, ownerAddress, "No stakers")
}

// An exit that has NOT matured is left alone.
func TestStaking_PayoutDoesNotFreeAnUnmaturedExit(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(rewardPeriod)
	CallContract(t, ct, "unstake", []byte(`{"amount":"400"}`), nil, alice, true, rewardGas, "")

	// One block before release: still locked, still pending, still on the books.
	ct.IncrementBlocks(28799)
	res := CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assert.NotContains(t, logLines(res), `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"400","pending":"0"}}`)
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"400","releaseBlock":"230400","claimable":false}],"total":"400","claimable":"0"`)
	// 600 staked plus 400 still unbonding keeps all 1000 locked. Her rewards are
	// spendable on top of that, which is why the lock is asserted directly
	// rather than by trying to move one token.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"600","pending":"400","claimable":"0","locked":"1000"`)

	// One block later it is freed.
	ct.IncrementBlocks(1)
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"400","pending":"0"}}`)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+bob+`","amount":"400"}`), nil, alice, true, maxGas, "")
}

// claimUnstake stays the guaranteed path, and the two cannot double-release.
//
// Auto-release only fires when a payout walks the account, which needs a
// non-zero rate, an owner still distributing, and the account inside the page.
// A staker who wants their tokens now must still be able to take them.
func TestStaking_ClaimStillWorksAlongsideAutoRelease(t *testing.T) {
	ct := rewardSetup(t)
	fundRC(ct, ownerAddress)
	CallContract(t, ct, "stake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	CallContract(t, ct, "unstake", []byte(`{"amount":"1000"}`), nil, alice, true, rewardGas, "")
	ct.IncrementBlocks(28800)

	// The staker claims for herself, before any payout.
	res := CallContract(t, ct, "claimUnstake", []byte(""), nil, alice, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"1000","pending":"0"}}`)

	// The payout then has nothing left to free -- it pays the reward and does
	// not claim the same 1000 a second time.
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assert.NotContains(t, logLines(res), `{"type":"unstakeClaimed","attributes":{"account":"hive:alice","amount":"1000","pending":"0"}}`)
	balanceIs(t, ct, alice, "1014")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"0","pending":"0","claimable":"0","locked":"0","available":"1014","balance":"1014"`)

	// Nothing to claim twice.
	assertAbort(t, ct, "claimUnstake", "", alice, "No pending unstakes")
}
