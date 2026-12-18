package contract_test

import (
	"testing"
)

// ===================================
// Token Lifecycle Test
// ===================================
// This test simulates a realistic token lifecycle from creation through
// various usage patterns including minting, transfers, allowances, burns,
// and supply updates. It covers common DeFi patterns like DEX swaps,
// treasury management, and community distributions.

func TestTokenLifecycle(t *testing.T) {
	ct := SetupContractTest()

	// =========================================
	// PHASE 1: Contract Creation & Initial Setup
	// =========================================

	// Initialize contract - contract owner becomes token owner
	CallContract(t, ct, "init", DefaultInitPayload, nil, ownerAddress, true, uint(100_000_000), "")

	// Verify initial state
	CallContract(t, ct, "getOwner", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"owner":"hive:tibfox"}`)
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"0"}`)
	CallContract(t, ct, "isPaused", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"paused":false}`)
	CallContract(t, ct, "getInfo", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"name":"Magi Token","symbol":"MAGI","decimals":"3","maxSupply":"1000000000"}`)

	// =========================================
	// PHASE 2: Initial Token Distribution
	// =========================================

	// Owner mints initial supply for treasury (100,000 tokens)
	CallContract(t, ct, "mint", []byte(`{"amount":"100000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"100000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:tibfox"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"100000000"}`)

	// Distribute to team members
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:alice","amount":"10000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:bob","amount":"10000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:charlie","amount":"5000000"}`), nil, ownerAddress, true, uint(100_000_000), "")

	// Verify distribution
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:tibfox"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"75000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:alice"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"10000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:bob"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"10000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:charlie"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"5000000"}`)

	// =========================================
	// PHASE 3: DEX Integration (Allowance Pattern)
	// =========================================

	// Alice approves DEX to spend her tokens for trading
	CallContract(t, ct, "approve", []byte(`{"spender":"hive:dex","amount":"5000000"}`), nil, "hive:alice", true, uint(100_000_000), "")
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:alice","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"5000000"}`)

	// Bob also approves DEX
	CallContract(t, ct, "approve", []byte(`{"spender":"hive:dex","amount":"3000000"}`), nil, "hive:bob", true, uint(100_000_000), "")

	// DEX executes swap: Alice sells 2M tokens to Dave
	CallContract(t, ct, "transferFrom", []byte(`{"from":"hive:alice","to":"hive:dave","amount":"2000000"}`), nil, "hive:dex", true, uint(100_000_000), "")

	// Verify post-swap state
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:alice"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"8000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:dave"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"2000000"}`)
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:alice","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"3000000"}`)

	// DEX executes another swap: Bob sells 1.5M tokens to Eve
	CallContract(t, ct, "transferFrom", []byte(`{"from":"hive:bob","to":"hive:eve","amount":"1500000"}`), nil, "hive:dex", true, uint(100_000_000), "")

	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:bob"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"8500000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:eve"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"1500000"}`)

	// =========================================
	// PHASE 4: Peer-to-Peer Transfers
	// =========================================

	// Dave sends tokens to multiple recipients
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:frank","amount":"500000"}`), nil, "hive:dave", true, uint(100_000_000), "")
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:grace","amount":"300000"}`), nil, "hive:dave", true, uint(100_000_000), "")

	// Charlie sends to Eve
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:eve","amount":"1000000"}`), nil, "hive:charlie", true, uint(100_000_000), "")

	// Verify balances
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:dave"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"1200000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:frank"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"500000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:grace"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"300000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:eve"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"2500000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:charlie"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"4000000"}`)

	// =========================================
	// PHASE 5: Allowance Management (Increase/Decrease)
	// =========================================

	// Alice increases her DEX allowance for more trading
	CallContract(t, ct, "increaseAllowance", []byte(`{"spender":"hive:dex","amount":"2000000"}`), nil, "hive:alice", true, uint(100_000_000), "")
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:alice","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"5000000"}`)

	// Bob decides to reduce his DEX allowance
	CallContract(t, ct, "decreaseAllowance", []byte(`{"spender":"hive:dex","amount":"1000000"}`), nil, "hive:bob", true, uint(100_000_000), "")
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:bob","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"500000"}`)

	// Eve approves a payment processor
	CallContract(t, ct, "approve", []byte(`{"spender":"hive:payments","amount":"1000000"}`), nil, "hive:eve", true, uint(100_000_000), "")

	// Payment processor charges Eve for a service
	CallContract(t, ct, "transferFrom", []byte(`{"from":"hive:eve","to":"hive:merchant","amount":"250000"}`), nil, "hive:payments", true, uint(100_000_000), "")

	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:eve"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"2250000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:merchant"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"250000"}`)
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:eve","spender":"hive:payments"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"750000"}`)

	// =========================================
	// PHASE 6: Token Burns (Deflationary Mechanism)
	// =========================================

	// Treasury burns some tokens to reduce supply
	CallContract(t, ct, "burn", []byte(`{"amount":"5000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"95000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:tibfox"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"70000000"}`)

	// Alice burns some of her tokens
	CallContract(t, ct, "burn", []byte(`{"amount":"1000000"}`), nil, "hive:alice", true, uint(100_000_000), "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"94000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:alice"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"7000000"}`)

	// =========================================
	// PHASE 7: Additional Minting (Supply Expansion)
	// =========================================

	// Owner mints additional tokens for a new partnership
	CallContract(t, ct, "mint", []byte(`{"amount":"10000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"104000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:tibfox"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"80000000"}`)

	// Distribute new tokens to partner
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:partner","amount":"10000000"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:partner"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"10000000"}`)

	// =========================================
	// PHASE 8: Emergency Pause & Recovery
	// =========================================

	// Owner pauses contract due to security concern
	CallContract(t, ct, "pause", []byte(""), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "isPaused", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"paused":true}`)

	// Transfers should fail while paused
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:someone","amount":"1000"}`), nil, "hive:alice", false, uint(100_000_000), "")
	CallContract(t, ct, "transferFrom", []byte(`{"from":"hive:alice","to":"hive:bob","amount":"1000"}`), nil, "hive:dex", false, uint(100_000_000), "")

	// But allowance management still works
	CallContract(t, ct, "approve", []byte(`{"spender":"hive:newdex","amount":"1000000"}`), nil, "hive:alice", true, uint(100_000_000), "")

	// Owner unpauses after security review
	CallContract(t, ct, "unpause", []byte(""), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "isPaused", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"paused":false}`)

	// Transfers work again
	CallContract(t, ct, "transfer", []byte(`{"to":"hive:bob","amount":"500000"}`), nil, "hive:alice", true, uint(100_000_000), "")

	// =========================================
	// PHASE 9: Ownership Transfer
	// =========================================

	// Transfer ownership to a multisig/DAO
	CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"hive:dao"}`), nil, ownerAddress, true, uint(100_000_000), "")
	CallContract(t, ct, "getOwner", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"owner":"hive:dao"}`)

	// Old owner can no longer mint
	CallContract(t, ct, "mint", []byte(`{"amount":"1000000"}`), nil, ownerAddress, false, uint(100_000_000), "")

	// New owner (DAO) can mint
	CallContract(t, ct, "mint", []byte(`{"amount":"5000000"}`), nil, "hive:dao", true, uint(100_000_000), "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"109000000"}`)

	// =========================================
	// PHASE 10: Final State Verification
	// =========================================

	// Verify final balances of all participants
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:tibfox"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"70000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:dao"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"5000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:alice"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"6500000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:bob"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"9000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:charlie"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"4000000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:dave"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"1200000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:eve"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"2250000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:frank"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"500000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:grace"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"300000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:merchant"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"250000"}`)
	CallContract(t, ct, "balanceOf", []byte(`{"account":"hive:partner"}`), nil, "hive:anyone", true, uint(100_000_000), `{"balance":"10000000"}`)

	// Verify final supply matches sum of all balances
	// Total: 70M + 5M + 6.5M + 9M + 4M + 1.2M + 2.25M + 0.5M + 0.3M + 0.25M + 10M = 109M
	CallContract(t, ct, "totalSupply", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"totalSupply":"109000000"}`)

	// Verify remaining allowances
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:alice","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"5000000"}`)
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:alice","spender":"hive:newdex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"1000000"}`)
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:bob","spender":"hive:dex"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"500000"}`)
	CallContract(t, ct, "allowance", []byte(`{"owner":"hive:eve","spender":"hive:payments"}`), nil, "hive:anyone", true, uint(100_000_000), `{"allowance":"750000"}`)

	// Verify contract state
	CallContract(t, ct, "getOwner", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"owner":"hive:dao"}`)
	CallContract(t, ct, "isPaused", []byte(""), nil, "hive:anyone", true, uint(100_000_000), `{"paused":false}`)
}

// ===================================
// Staking Lifecycle Test
// ===================================
//
// TestTokenLifecycle above walks the ERC-20 surface end to end. This one walks
// everything built on top of it -- accrual, the reward pool, the explicit
// batch, the mint policy -- as ONE continuous run on ONE contract, because the
// behaviour tests each reset to a clean slate and so can never catch a defect
// that only shows up once state has a history.
//
// The numbers below were computed from the accrual rules independently of the
// implementation (reward = staked x rateBps x blocks / (10000 x periodBlocks),
// with the remainder carried), not read back out of a failing run. If the
// contract disagrees with any of them, one of the two is wrong.
//
// Parameters chosen so a period divides cleanly: 5% per 100,000 blocks, a
// 1,000-block unbonding delay, and burnIsFinal on.
func TestStakingLifecycle(t *testing.T) {
	const (
		period = 100_000
		delay  = 1_000
		dao    = "hive:dao"
	)

	ct := SetupContractTest()

	// The owner drives four payouts plus a dozen admin calls in a single run.
	// The 10,000 RC free tier does not regenerate in this harness, and a call
	// that runs out comes back with its gas pinned at what it could afford
	// rather than failing loudly -- so fund both owners before starting.
	fundRC(ct, ownerAddress)
	fundRC(ct, dao)

	// =========================================
	// PHASE 1: Launch with staking configured at init
	// =========================================

	res := CallContract(t, ct, "init",
		[]byte(`{"name":"Magi Token","symbol":"MAGI","decimals":3,"maxSupply":"1000000",`+
			`"unstakeBlocks":1000,"rewardBps":500,"rewardPeriodBlocks":100000,"burnIsFinal":true}`),
		// An init that switches accrual on costs ~150M gas (1498 RC) against a
		// plain init's ~90M: it parses four extra fields and seeds the
		// accumulator. It is a one-off, so it gets the payout ceiling.
		nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"burnPolicy","attributes":{"by":"hive:tibfox","burnIsFinal":"true"}}`)
	assertLogged(t, res, `{"type":"rewardRateChanged","attributes":{"by":"hive:tibfox","previousBps":"0","bps":"500","periodBlocks":"100000"}}`)

	CallContract(t, ct, "getInfo", []byte(""), nil, anyone, true, maxGas,
		`{"name":"Magi Token","symbol":"MAGI","decimals":"3","maxSupply":"1000000"}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"1000","blockHeight":"0","rateBps":"500","rewardPeriodBlocks":"100000","rewardPool":"0"}`)
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"0","maxSupply":"1000000","mintable":"1000000","burnIsFinal":true}`)

	// =========================================
	// PHASE 2: Issue and distribute
	// =========================================

	CallContract(t, ct, "mint", []byte(`{"amount":"500000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+alice+`","amount":"100000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+bob+`","amount":"60000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+carol+`","amount":"40000"}`), nil, ownerAddress, true, maxGas, "")
	balanceIs(t, ct, ownerAddress, "300000")

	// =========================================
	// PHASE 3: Fund the reward pool
	// =========================================

	// The pool is held as the balance of a reserved address, so funding it is a
	// transfer: supply does not move, and the tokens leave the owner for good
	// until defundRewards brings them back.
	res = CallContract(t, ct, "fundRewards", []byte(`{"amount":"50000"}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"rewardsFunded","attributes":{"by":"hive:tibfox","amount":"50000","pool":"50000"}}`)
	balanceIs(t, ct, ownerAddress, "250000")
	balanceIs(t, ct, poolAddr, "50000")
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"500000"}`)

	// =========================================
	// PHASE 4: Stakers join at different blocks
	// =========================================

	// Alice stakes her whole balance at block 0; Bob joins half a period later.
	res = CallContract(t, ct, "stake", []byte(`{"amount":"100000"}`), nil, alice, true, rewardGas, "")
	assertLogged(t, res, `{"type":"staked","attributes":{"account":"hive:alice","amount":"100000","staked":"100000","totalStaked":"100000"}}`)

	// Nothing has been earned yet, so there is nothing to pay.
	assertAbort(t, ct, "distributeRewards", `{}`, ownerAddress, "No rewards to distribute")

	ct.IncrementBlocks(period / 2)
	CallContract(t, ct, "stake", []byte(`{"amount":"60000"}`), nil, bob, true, rewardGas, "")
	ct.IncrementBlocks(period / 2)

	// =========================================
	// PHASE 5: First payout -- paid for blocks served, not for being present
	// =========================================

	// A full period for Alice (100000 x 5% = 5000), half a period for Bob
	// (60000 x 5% / 2 = 1500). Bob is not paid as though he had been there all
	// week.
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:alice","amount":"5000"}}`)
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:bob","amount":"1500"}}`)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"2","skipped":"0","next":"0","freed":"0","total":"6500"}}`)
	balanceIs(t, ct, alice, "105000")
	balanceIs(t, ct, bob, "61500")
	balanceIs(t, ct, poolAddr, "43500")
	// The owner paid nothing: the pool did.
	balanceIs(t, ct, ownerAddress, "250000")

	// Running it again in the same block pays nothing a second time.
	assertAbort(t, ct, "distributeRewards", `{}`, ownerAddress, "No rewards to distribute")
	balanceIs(t, ct, alice, "105000")

	// =========================================
	// PHASE 6: A late joiner, and a MISSED payout
	// =========================================

	CallContract(t, ct, "stake", []byte(`{"amount":"40000"}`), nil, carol, true, rewardGas, "")

	// Two periods pass with no payout at all -- the operator missed a week.
	ct.IncrementBlocks(period * 2)
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")

	// Everyone is paid for two periods in one call. Nobody is paid twice, and
	// nobody loses the missed week.
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"3","skipped":"0","next":"0","freed":"0","total":"20000"}}`)
	balanceIs(t, ct, alice, "115000") // +10000
	balanceIs(t, ct, bob, "67500")    // +6000
	balanceIs(t, ct, carol, "44000")  // +4000
	balanceIs(t, ct, poolAddr, "23500")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"200000","stakers":"3","unstakeBlocks":"1000","blockHeight":"300000","rateBps":"500","rewardPeriodBlocks":"100000","rewardPool":"23500"}`)

	// =========================================
	// PHASE 7: A mid-period exit, and a rate change
	// =========================================

	ct.IncrementBlocks(period / 2)
	res = CallContract(t, ct, "unstake", []byte(`{"amount":"60000"}`), nil, bob, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeRequested","attributes":{"account":"hive:bob","amount":"60000","releaseBlock":"351000","unstakeBlocks":"1000","staked":"0","totalStaked":"140000"}}`)
	CallContract(t, ct, "pendingUnstakes", []byte(`{"account":"`+bob+`"}`), nil, anyone, true, maxGas,
		`{"entries":[{"amount":"60000","releaseBlock":"351000","claimable":false}],"total":"60000","claimable":"0","blockHeight":"350000"`)

	// The owner doubles the yield. It must not reprice the half period Bob just
	// served, nor anything anyone else has already earned.
	res = CallContract(t, ct, "setRewardRate", []byte(`{"bps":1000}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"rewardRateChanged","attributes":{"by":"hive:tibfox","previousBps":"500","bps":"1000","periodBlocks":"100000"}}`)

	// Half a period at the OLD 5%: Alice 2500, Carol 1000, and Bob 1500 for the
	// blocks he served before leaving -- paid although his stake is now zero.
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"3","skipped":"0","next":"0","freed":"0","total":"5000"}}`)
	balanceIs(t, ct, alice, "117500")
	balanceIs(t, ct, bob, "69000")
	balanceIs(t, ct, carol, "45000")
	balanceIs(t, ct, poolAddr, "18500")

	// =========================================
	// PHASE 8: The unbonding window earns, and pays on release
	// =========================================

	ct.IncrementBlocks(delay)
	res = CallContract(t, ct, "claimUnstake", []byte(""), nil, bob, true, rewardGas, "")
	assertLogged(t, res, `{"type":"unstakeClaimed","attributes":{"account":"hive:bob","amount":"60000","pending":"0"}}`)

	// Claiming does not forfeit what the unbonding amount earned while locked:
	// 60000 over 1000 blocks at the rate in force when he asked = 30.
	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:bob","amount":"30"}}`)
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:tibfox","start":"0","paid":"3","skipped":"0","next":"0","freed":"0","total":"170"}}`)
	balanceIs(t, ct, alice, "117600") // 1000 blocks at the new 10%
	balanceIs(t, ct, bob, "69030")
	balanceIs(t, ct, carol, "45040")
	balanceIs(t, ct, poolAddr, "18330")

	// Square at last, Bob leaves the staker set and stops costing a payout.
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"140000","stakers":"2","unstakeBlocks":"1000","blockHeight":"351000","rateBps":"1000","rewardPeriodBlocks":"100000","rewardPool":"18330"}`)
	// His tokens are unlocked and spendable again.
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+bob+`"}`), nil, anyone, true, maxGas,
		`{"staked":"0","pending":"0","claimable":"0","locked":"0","available":"69030","balance":"69030","payable":"0","accrued":"0"`)

	// =========================================
	// PHASE 9: An explicit payout alongside the calculated one
	// =========================================

	// Same pool, amounts named by the owner rather than computed.
	res = CallContract(t, ct, "payRewards",
		[]byte(`{"payouts":[{"to":"`+alice+`","amount":"1000"},{"to":"`+carol+`","amount":"500"}]}`),
		nil, ownerAddress, true, rewardGas, "")
	assertLogged(t, res, `{"type":"transfer","attributes":{"from":"reward_pool","to":"hive:alice","amount":"1000"}}`)
	balanceIs(t, ct, alice, "118600")
	balanceIs(t, ct, carol, "45540")
	balanceIs(t, ct, poolAddr, "16830")

	// =========================================
	// PHASE 10: Burning under burnIsFinal
	// =========================================

	// Alice holds 118600 with 100000 staked, so 18600 may leave.
	CallContract(t, ct, "burn", []byte(`{"amount":"18601"}`), nil, alice, false, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"600"}`), nil, alice, true, maxGas, "")

	// Circulating supply fell, but the burn did NOT reopen the cap: mintable
	// stays at maxSupply minus everything ever minted.
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"499400","minted":"500000","maxSupply":"1000000","mintable":"500000","burnIsFinal":true}`)

	// =========================================
	// PHASE 11: Withdraw from the pool, then hand the contract over
	// =========================================

	res = CallContract(t, ct, "defundRewards", []byte(`{"amount":"6830"}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"rewardsDefunded","attributes":{"by":"hive:tibfox","amount":"6830","pool":"10000"}}`)
	balanceIs(t, ct, ownerAddress, "256830")
	balanceIs(t, ct, poolAddr, "10000")
	// Not a token more than the pool holds.
	assertAbort(t, ct, "defundRewards", `{"amount":"10001"}`, ownerAddress, "Reward pool is short")

	CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"`+dao+`"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "getOwner", []byte(""), nil, anyone, true, maxGas, `{"owner":"hive:dao"}`)
	// The old owner keeps his tokens but loses the controls.
	assertPostingRejected(t, ct, "distributeRewards", `{}`, dao)
	CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "defundRewards", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")

	// =========================================
	// PHASE 12: The pool runs dry under the new owner
	// =========================================

	// A full period at 10% owes 10000 + 4000 = 14000, and the pool holds 10000.
	ct.IncrementBlocks(period)
	assertAbort(t, ct, "distributeRewards", `{}`, dao, "Reward pool is short")

	// The abort reverted cleanly: nothing was settled, nothing was paid, and
	// the accrual is still owed in full.
	balanceIs(t, ct, alice, "118000")
	balanceIs(t, ct, poolAddr, "10000")
	CallContract(t, ct, "stakeOf", []byte(`{"account":"`+alice+`"}`), nil, anyone, true, maxGas,
		`{"staked":"100000","pending":"0","claimable":"0","locked":"100000","available":"18000","balance":"118000","payable":"10000"`)

	// The DAO holds no tokens, so it cannot fund the pool itself -- but the
	// pool is an ordinary balance, so anyone may top it up.
	CallContract(t, ct, "fundRewards", []byte(`{"amount":"20000"}`), nil, dao, false, maxGas, "")
	CallContract(t, ct, "transfer", []byte(`{"to":"`+poolAddr+`","amount":"20000"}`), nil, ownerAddress, true, maxGas, "")
	balanceIs(t, ct, poolAddr, "30000")

	res = CallContract(t, ct, "distributeRewards", []byte(`{}`), nil, dao, true, rewardGas, "")
	assertLogged(t, res, `{"type":"rewardsDistributed","attributes":{"by":"hive:dao","start":"0","paid":"2","skipped":"0","next":"0","freed":"0","total":"14000"}}`)
	balanceIs(t, ct, alice, "128000")
	balanceIs(t, ct, carol, "49540")
	balanceIs(t, ct, poolAddr, "16000")

	// =========================================
	// PHASE 13: Final state
	// =========================================

	balanceIs(t, ct, ownerAddress, "236830")
	balanceIs(t, ct, dao, "0")
	balanceIs(t, ct, alice, "128000")
	balanceIs(t, ct, bob, "69030")
	balanceIs(t, ct, carol, "49540")
	balanceIs(t, ct, poolAddr, "16000")

	// The invariant the pool design exists to preserve: supply is still exactly
	// the sum of every balance, the reward pool's included.
	// 236830 + 0 + 128000 + 69030 + 49540 + 16000 = 499400
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"499400"}`)
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"140000","stakers":"2","unstakeBlocks":"1000","blockHeight":"451000","rateBps":"1000","rewardPeriodBlocks":"100000","rewardPool":"16000"}`)
	CallContract(t, ct, "isPaused", []byte(""), nil, anyone, true, maxGas, `{"paused":false}`)
}
