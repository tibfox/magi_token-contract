package main

// ===================================
// MAGI Token - Staking Internals
// ===================================
//
// Staking LOCKS tokens, it does not move them: a staked balance stays under
// bal|<account>, so balanceOf and totalSupply keep reporting everything an
// account holds. What staking changes is how much of that balance may leave:
//
//	locked(a)    = staked(a) + sum(pending unstake amounts of a)
//	available(a) = balance(a) - locked(a)
//
// and every debit path (transfer, transferFrom, burn, reward payouts) spends
// through decSpendable, which refuses to dip into locked.
//
// Unstaking is a two-step: unstake moves an amount out of staked into a pending
// entry stamped with the block it matures at, and claimUnstake unlocks the
// matured entries. The amount stays locked for the whole unbonding delay, so
// the delay cannot be side-stepped by unstaking and transferring at once.

import (
	"magi_token/sdk"
	"math/big"
	"strconv"
	"strings"
)

const (
	// defaultUnstakeBlocks is the unbonding delay when init did not set one:
	// 28800 blocks is ~24h at Hive's 3s blocks.
	defaultUnstakeBlocks = 28800
	// maxUnstakeBlocks caps the delay the owner may configure (~1 year at 3s
	// blocks), so the period can never be set beyond a staker's horizon.
	maxUnstakeBlocks = 10512000
	// maxPendingUnstakes bounds the per-account unbonding queue, which bounds
	// both the value stored under unb| and the work each debit path does.
	maxPendingUnstakes = 8
	// maxRewardRows bounds one payRewards batch. Gas usually bites first.
	maxRewardRows = 500
	// maxPayoutPage caps how many stakers one distributeRewards call may walk.
	//
	// The ceiling is not the contract -- a single call was driven to 40,000
	// stakers, linear throughout -- it is the node's SIMULATE path, which caps
	// rc_limit at 100,000 on simulateContractCalls. A payout that cannot be
	// dry-run has to be broadcast blind, so the default page is sized to stay
	// under that cap for every caller type that really exists.
	//
	// Cost scales with the length of the account NAMES, because every staker
	// means two keyed state round-trips. Measured RC per staker:
	//
	//	  8 chars (hive:s01)              398  => 251 fit
	//	 21 chars (hive: + 16-char max)   502  => 199 fit
	//	 59 chars (an EVM DID)            806  => 124 fit
	//	128 chars                        1358  =>  73 fit
	//	256 chars (validateAddress max)  2383  =>  41 fit
	//
	// 100 clears the 59-char EVM/DID case with ~20% headroom, which covers
	// every caller the node actually produces (hive: + <=16, a <=59-char DID, or
	// a 47-char contract: id). 150 would NOT: 150 EVM-DID stakers cost 120,900
	// RC and cannot be simulated.
	maxPayoutPage = 100
	// bpsDenominator: reward rates are basis points, 10000 = 100%.
	bpsDenominator = 10000
	// rewardPoolAddress holds the reward pool as an ORDINARY BALANCE, so
	// totalSupply still equals the sum of all balances and balanceOf reports
	// the pool like any other holder. No new accounting, and transfer and burn
	// pay nothing for a feature only the owner uses.
	//
	// Nothing can ever spend it but this contract. The node prefixes every
	// entry of an operation's required_auths with "hive:" as soon as it parses
	// the L1 op (go-vsc-node state_engine.go, "cj.RequiredAuths[idx] = \"hive:\"
	// + auth"), and msg.caller is RequiredAuths[0], so a caller is always a
	// prefixed address and a bare name cannot be one. There is no key that
	// signs for this address because it is not an account.
	//
	// Transfers TO it are allowed on purpose: anyone may top the pool up.
	rewardPoolAddress = "reward_pool"
	// defaultRewardPeriodBlocks is what "rateBps per period" means when init
	// did not say: 201600 blocks is ~1 week at Hive's 3s blocks. Fixed at init
	// and never changeable -- it is the unit the accumulator has been measured
	// in since genesis. The owner changes the yield through rateBps.
	defaultRewardPeriodBlocks = 201600
	// maxRewardPeriodBlocks caps the period init may set (~10 years), so the
	// denominator cannot be set so large that every reward floors to nothing.
	maxRewardPeriodBlocks = 105120000
)

// ===================================
// State Keys
// ===================================
//
// Addresses are checked for '|' by validateAddress, so no account can forge a
// key in another namespace.

func stakeKey(account string) string     { return "stk|" + account }
func unbondKey(account string) string    { return "unb|" + account }
func stakerSlotKey(i uint64) string      { return "sidx|" + strconv.FormatUint(i, 10) }
func stakerPosKey(account string) string { return "spos|" + account }
func accrualKey(account string) string   { return "acc|" + account }

const (
	totalStakedKey   = "stake_total"
	unstakeBlocksKey = "unstake_blocks"
	stakerCountKey   = "stakers_n"
	rateBpsKey       = "rate_bps"
	rewardPeriodKey  = "rate_period"
	accKey           = "rate_acc"
	accBlockKey      = "rate_acc_blk"
)

// ===================================
// Environment
// ===================================

// blockHeight returns the height of the block this call is executing in.
func blockHeight() uint64 {
	h := sdk.GetEnvKey("block.height")
	if h == nil || *h == "" {
		sdk.Abort("Block height unavailable")
	}
	v, err := strconv.ParseUint(*h, 10, 64)
	if err != nil {
		sdk.Abort("Invalid block height")
	}
	return v
}

// ===================================
// Staked Amounts
// ===================================

func getStaked(account string) *big.Int {
	s := sdk.StateGetObject(stakeKey(account))
	if s == nil || *s == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*s))
}

func setStaked(account string, amount *big.Int) {
	if amount.Sign() == 0 {
		sdk.StateDeleteObject(stakeKey(account))
		return
	}
	sdk.StateSetObject(stakeKey(account), string(bigIntToBytes(amount)))
}

func getTotalStaked() *big.Int {
	s := sdk.StateGetObject(totalStakedKey)
	if s == nil || *s == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*s))
}

func setTotalStaked(amount *big.Int) {
	sdk.StateSetObject(totalStakedKey, string(bigIntToBytes(amount)))
}

// ===================================
// Unbonding Queue
// ===================================

// unbondEntry is one pending unstake: Amount unlocks once the chain reaches
// ReleaseBlock, and Reward is what the amount earns for sitting out the delay,
// priced at the rate in force when the unstake was requested (see
// unbondReward). Reward is a numerator in token*bps*blocks and is zeroed once
// settle has handed it to the account's accrual.
type unbondEntry struct {
	ReleaseBlock uint64
	Amount       *big.Int
	Reward       *big.Int
}

// The queue is stored as "<releaseBlock>:<amount>:<reward>,...", oldest first,
// at most maxPendingUnstakes entries.
func getUnbonding(account string) []unbondEntry {
	raw := sdk.StateGetObject(unbondKey(account))
	if raw == nil || *raw == "" {
		return nil
	}
	parts := strings.Split(*raw, ",")
	entries := make([]unbondEntry, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		fields := strings.Split(part, ":")
		if len(fields) != 3 || fields[0] == "" {
			sdk.Abort("Corrupt unbonding entry")
		}
		h, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			sdk.Abort("Corrupt unbonding entry")
		}
		entries = append(entries, unbondEntry{
			ReleaseBlock: h,
			Amount:       parseBigInt(fields[1]),
			Reward:       parseBigInt(fields[2]),
		})
	}
	return entries
}

func setUnbonding(account string, entries []unbondEntry) {
	if len(entries) == 0 {
		sdk.StateDeleteObject(unbondKey(account))
		return
	}
	var b strings.Builder
	for i, e := range entries {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(e.ReleaseBlock, 10))
		b.WriteByte(':')
		b.WriteString(e.Amount.String())
		b.WriteByte(':')
		b.WriteString(e.Reward.String())
	}
	sdk.StateSetObject(unbondKey(account), b.String())
}

// pendingTotal sums a queue; claimableTotal sums only what has matured.
func pendingTotal(entries []unbondEntry) *big.Int {
	total := new(big.Int)
	for _, e := range entries {
		total = safeAdd(total, e.Amount)
	}
	return total
}

func claimableTotal(entries []unbondEntry, height uint64) *big.Int {
	total := new(big.Int)
	for _, e := range entries {
		if e.ReleaseBlock <= height {
			total = safeAdd(total, e.Amount)
		}
	}
	return total
}

// ===================================
// Locked vs Spendable Balance
// ===================================

// lockedOf is everything the account may not spend: staked plus unbonding.
func lockedOf(account string) *big.Int {
	return safeAdd(getStaked(account), pendingTotal(getUnbonding(account)))
}

// availableOf is balance minus locked, floored at zero.
func availableOf(account string) *big.Int {
	avail := new(big.Int).Sub(getBalanceInternal(account), lockedOf(account))
	if avail.Sign() < 0 {
		return new(big.Int)
	}
	return avail
}

// decSpendable debits an account, refusing to spend staked or unbonding
// tokens. Every path that takes tokens away from an account goes through here:
// transfer, transferFrom, burn and the two reward payouts.
func decSpendable(account string, amount *big.Int) {
	locked := lockedOf(account)
	if locked.Sign() > 0 {
		free := new(big.Int).Sub(getBalanceInternal(account), locked)
		if free.Cmp(amount) < 0 {
			sdk.Abort("Insufficient unlocked balance: amount is staked or unbonding")
		}
	}
	decBalance(account, amount)
}

// ===================================
// Staker Index
// ===================================
//
// distributeRewards has to walk every staker, and contract state cannot be
// iterated, so stakers are kept in an array: stakers_n holds the length,
// sidx|<i> the address in slot i, spos|<address> its slot + 1 (0 = absent).
// Removal swaps in the last slot, so slot order is not stable across calls.

func stakerCount() uint64 {
	c := sdk.StateGetObject(stakerCountKey)
	if c == nil || *c == "" {
		return 0
	}
	v, err := strconv.ParseUint(*c, 10, 64)
	if err != nil {
		sdk.Abort("Corrupt staker index")
	}
	return v
}

func setStakerCount(n uint64) {
	sdk.StateSetObject(stakerCountKey, strconv.FormatUint(n, 10))
}

func stakerAt(i uint64) string {
	a := sdk.StateGetObject(stakerSlotKey(i))
	if a == nil || *a == "" {
		sdk.Abort("Corrupt staker index")
	}
	return *a
}

func addStaker(account string) {
	if p := sdk.StateGetObject(stakerPosKey(account)); p != nil && *p != "" {
		return
	}
	n := stakerCount()
	sdk.StateSetObject(stakerSlotKey(n), account)
	sdk.StateSetObject(stakerPosKey(account), strconv.FormatUint(n+1, 10))
	setStakerCount(n + 1)
}

func removeStaker(account string) {
	p := sdk.StateGetObject(stakerPosKey(account))
	if p == nil || *p == "" {
		return
	}
	pos, err := strconv.ParseUint(*p, 10, 64)
	if err != nil || pos == 0 {
		sdk.Abort("Corrupt staker index")
	}
	n := stakerCount()
	if pos > n {
		sdk.Abort("Corrupt staker index")
	}
	slot := pos - 1
	last := n - 1
	if slot != last {
		moved := stakerAt(last)
		sdk.StateSetObject(stakerSlotKey(slot), moved)
		sdk.StateSetObject(stakerPosKey(moved), strconv.FormatUint(slot+1, 10))
	}
	sdk.StateDeleteObject(stakerSlotKey(last))
	sdk.StateDeleteObject(stakerPosKey(account))
	setStakerCount(last)
}

// pruneStaker drops an account from the array once it is square: nothing
// staked, nothing unbonding and nothing accrued. Until all three are true it
// has to stay, because the payout finds stakers only by walking this array --
// an account dropped while still owed would never be paid.
//
// This is why unstaking to zero does NOT remove a staker: at that moment they
// are still owed the blocks they served, and usually the whole unbonding window
// on top.
func pruneStaker(account string) {
	if getStaked(account).Sign() != 0 {
		return
	}
	if len(getUnbonding(account)) != 0 {
		return
	}
	// Anything still PAYABLE keeps the account in the set -- a payout that could
	// not afford it must be able to find the account again on the next run.
	//
	// Sub-token dust does not. With no stake and nothing unbonding there is
	// nothing left that could grow it to a whole token, so an account carrying
	// only dust would otherwise sit in the array forever, costing the owner RC
	// on every payout for a reward that can never be paid. The dust itself is
	// KEPT in acr|: if the account ever stakes again it is added back with its
	// remainder intact, and goes on from there.
	if getAccrued(account).Cmp(rewardDenominator()) >= 0 {
		return
	}
	removeStaker(account)
	clearAccrualIfEmpty(account)
}

// clearAccrualIfEmpty drops a pruned account's accrual record when there is
// nothing in it worth keeping. Dust is kept: a returning staker picks up its
// remainder where it left off. The stale checkpoint is harmless either way,
// because the settle that precedes a stake rewrites it before any accrual can
// be credited.
func clearAccrualIfEmpty(account string) {
	if getAccrued(account).Sign() == 0 {
		sdk.StateDeleteObject(accrualKey(account))
	}
}

// ===================================
// Reward Pool
// ===================================

// getRewardPool is what the pool holds right now.
func getRewardPool() *big.Int {
	return getBalanceInternal(rewardPoolAddress)
}

// payFromPool takes tokens out of the pool to pay rewards. Both payouts spend
// through here, so the pool is the single source of reward tokens and the only
// thing that has to be funded.
func payFromPool(amount *big.Int) {
	pool := getRewardPool()
	if pool.Cmp(amount) < 0 {
		sdk.Abort("Reward pool is short: fund it with fundRewards")
	}
	decBalance(rewardPoolAddress, amount)
}

// ===================================
// Unbonding Period
// ===================================

// getUnstakeBlocks returns the configured delay. An explicitly stored 0 means
// instant unstaking; an unset key means the default.
func getUnstakeBlocks() uint64 {
	v := sdk.StateGetObject(unstakeBlocksKey)
	if v == nil || *v == "" {
		return defaultUnstakeBlocks
	}
	n, err := strconv.ParseUint(*v, 10, 64)
	if err != nil {
		return defaultUnstakeBlocks
	}
	return n
}

func setUnstakeBlocks(blocks uint64) {
	sdk.StateSetObject(unstakeBlocksKey, strconv.FormatUint(blocks, 10))
}

// ===================================
// Events
// ===================================

func emitStaked(account string, amount, staked, totalStaked *big.Int) {
	emitEvent("staked", [][2]string{
		{"account", account},
		{"amount", amount.String()},
		{"staked", staked.String()},
		{"totalStaked", totalStaked.String()},
	})
}

func emitUnstakeRequested(account string, amount, staked, totalStaked *big.Int, releaseBlock, unstakeBlocks uint64) {
	emitEvent("unstakeRequested", [][2]string{
		{"account", account},
		{"amount", amount.String()},
		{"releaseBlock", strconv.FormatUint(releaseBlock, 10)},
		{"unstakeBlocks", strconv.FormatUint(unstakeBlocks, 10)},
		{"staked", staked.String()},
		{"totalStaked", totalStaked.String()},
	})
}

func emitUnstakeClaimed(account string, amount, stillPending *big.Int) {
	emitEvent("unstakeClaimed", [][2]string{
		{"account", account},
		{"amount", amount.String()},
		{"pending", stillPending.String()},
	})
}

func emitUnstakePeriodChanged(by string, previous, blocks uint64) {
	emitEvent("unstakePeriodChanged", [][2]string{
		{"by", by},
		{"previousBlocks", strconv.FormatUint(previous, 10)},
		{"blocks", strconv.FormatUint(blocks, 10)},
	})
}

// emitRewardsDistributed reports one page of a payout.
//
// next is where the following page starts, or 0 when the sweep has reached the
// end, so an operator can drive paging straight off the log without separately
// reading stakingInfo. paid+skipped always equals the window size, so
// start+paid+skipped == next while a sweep is in progress.
func emitRewardsDistributed(by string, start, count, skipped, next, freed uint64, total *big.Int) {
	emitEvent("rewardsDistributed", [][2]string{
		{"by", by},
		{"start", strconv.FormatUint(start, 10)},
		{"paid", strconv.FormatUint(count, 10)},
		{"skipped", strconv.FormatUint(skipped, 10)},
		{"next", strconv.FormatUint(next, 10)},
		// freed counts the matured exits this page completed on their stakers'
		// behalf; each also emits its own unstakeClaimed.
		{"freed", strconv.FormatUint(freed, 10)},
		{"total", total.String()},
	})
}

func emitRewardsPaid(by string, count uint64, total *big.Int) {
	emitEvent("rewardsPaid", [][2]string{
		{"by", by},
		{"paid", strconv.FormatUint(count, 10)},
		{"total", total.String()},
	})
}

func emitRewardRateChanged(by string, previous, bps, periodBlocks uint64) {
	emitEvent("rewardRateChanged", [][2]string{
		{"by", by},
		{"previousBps", strconv.FormatUint(previous, 10)},
		{"bps", strconv.FormatUint(bps, 10)},
		{"periodBlocks", strconv.FormatUint(periodBlocks, 10)},
	})
}

func emitRewardsFunded(by string, amount, pool *big.Int) {
	emitEvent("rewardsFunded", [][2]string{
		{"by", by},
		{"amount", amount.String()},
		{"pool", pool.String()},
	})
}

func emitRewardsDefunded(by string, amount, pool *big.Int) {
	emitEvent("rewardsDefunded", [][2]string{
		{"by", by},
		{"amount", amount.String()},
		{"pool", pool.String()},
	})
}
