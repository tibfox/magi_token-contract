package main

// =========================================
// MAGI Token - Staking Exported WASM Functions
// =========================================

import (
	"magi_token/sdk"
	"math/big"
)

// ===================================
// Staking Actions
// ===================================

// Stake locks an amount of the caller's own balance.
// Payload: {"amount":"100"}
//
// The tokens stay in the caller's balance (balanceOf is unchanged) but can no
// longer be transferred or burned until they are unstaked and claimed.
//
//go:wasmexport stake
func Stake(payload *string) *string {
	assertInit()
	assertNotPaused()

	var p StakePayload
	parsePayload(payload, &p)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}

	caller := sdk.RequireActiveCaller()

	// Bank the blocks already served at the OLD stake before the stake changes,
	// so topping up never back-pays the new amount for blocks it did not serve.
	// This also sets a first-time staker's checkpoint to the accumulator as it
	// stands now, which is what stops them earning for blocks before they
	// arrived.
	settle(caller)

	// The amount must be free: already-locked tokens cannot be staked twice.
	staked := getStaked(caller)
	locked := safeAdd(staked, pendingTotal(getUnbonding(caller)))
	if getBalanceInternal(caller).Cmp(safeAdd(locked, p.Amount)) < 0 {
		sdk.Abort("Insufficient unlocked balance: amount is staked or unbonding")
	}

	newStaked := safeAdd(staked, p.Amount)
	newTotal := safeAdd(getTotalStaked(), p.Amount)
	setStaked(caller, newStaked)
	setTotalStaked(newTotal)
	if staked.Sign() == 0 {
		addStaker(caller)
	}

	emitStaked(caller, p.Amount, newStaked, newTotal)
	return jsonResponse(SuccessResponse{Success: true})
}

// Unstake starts unbonding an amount of the caller's stake.
// Payload: {"amount":"100"}
//
// The amount leaves the stake (it stops earning distributeRewards) but stays
// LOCKED until unstakeBlocks have passed, after which claimUnstake releases it.
// Each request carries its own release height, so a later setUnstakePeriod
// never moves an already pending one.
//
//go:wasmexport unstake
func Unstake(payload *string) *string {
	assertInit()
	assertNotPaused()

	var p UnstakePayload
	parsePayload(payload, &p)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}

	caller := sdk.RequireActiveCaller()

	// Bank what the stake has earned up to this block before any of it leaves.
	// This is what makes leaving mid-period safe: the blocks served are already
	// the staker's, and the next payout hands them over.
	settle(caller)

	staked := getStaked(caller)
	if staked.Cmp(p.Amount) < 0 {
		sdk.Abort("Insufficient staked balance")
	}

	entries := getUnbonding(caller)
	if len(entries) >= maxPendingUnstakes {
		sdk.Abort("Too many pending unstakes: claim the matured ones first")
	}

	newStaked := safeSub(staked, p.Amount)
	newTotal := safeSub(getTotalStaked(), p.Amount)
	setStaked(caller, newStaked)
	setTotalStaked(newTotal)
	// The staker STAYS on the books even at zero stake: they are still owed
	// whatever has accrued and whatever this exit earns, and the payout walks
	// this array to find them. They are pruned once they are square -- see
	// pruneStaker.

	unstakeBlocks := getUnstakeBlocks()
	releaseBlock := blockHeight() + unstakeBlocks
	setUnbonding(caller, append(entries, unbondEntry{
		ReleaseBlock: releaseBlock,
		Amount:       p.Amount,
		// The amount goes on earning while it is locked, priced now and handed
		// over at the release block.
		Reward: unbondReward(p.Amount, unstakeBlocks),
	}))

	emitUnstakeRequested(caller, p.Amount, newStaked, newTotal, releaseBlock, unstakeBlocks)
	return jsonResponse(SuccessResponse{Success: true})
}

// ClaimUnstake unlocks every matured unstake request of the caller.
// No payload.
//
// Nothing moves between accounts: the tokens were in the caller's balance the
// whole time, and this releases the lock on them.
//
//go:wasmexport claimUnstake
func ClaimUnstake(_ *string) *string {
	assertInit()
	assertNotPaused()

	caller := sdk.RequireActiveCaller()

	// Settle BEFORE dropping matured entries: a matured entry still holds the
	// reward for its delay, and settle is what moves it into the account's
	// accrual. Removing the entry first would throw that reward away.
	settle(caller)

	entries := getUnbonding(caller)
	if len(entries) == 0 {
		sdk.Abort("No pending unstakes")
	}

	height := blockHeight()
	claimed := new(big.Int)
	remaining := make([]unbondEntry, 0, len(entries))
	for _, e := range entries {
		if e.ReleaseBlock <= height {
			claimed = safeAdd(claimed, e.Amount)
			continue
		}
		remaining = append(remaining, e)
	}
	if claimed.Sign() == 0 {
		sdk.Abort("Nothing to claim yet")
	}

	setUnbonding(caller, remaining)
	pruneStaker(caller)
	emitUnstakeClaimed(caller, claimed, pendingTotal(remaining))
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Staking Administration
// ===================================

// SetUnstakePeriod sets how many blocks unstaking takes. Owner only.
// Payload: {"blocks":28800}
//
// Only requests made after this call use the new period; 0 means instant.
//
//go:wasmexport setUnstakePeriod
func SetUnstakePeriod(payload *string) *string {
	assertInit()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}

	var p SetUnstakePeriodPayload
	parsePayload(payload, &p)
	if !p.HasBlocks {
		sdk.Abort("Blocks required")
	}
	if p.Blocks > maxUnstakeBlocks {
		sdk.Abort("Unstake period exceeds maximum")
	}

	previous := getUnstakeBlocks()
	setUnstakeBlocks(p.Blocks)
	emitUnstakePeriodChanged(owner, previous, p.Blocks)
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Reward Distribution (owner only)
// ===================================

// DistributeRewards pays every staker in the range what they have ACCRUED: the
// blocks their tokens were staked, times the configured rate. The owner pushes;
// stakers never pull.
//
// There is no bps in the payload any more. The rate lives in contract state
// (setRewardRate) because a reward earned per block has to be priced by the
// rate in force when it was earned, not by whatever the caller passes at payout
// time. That is the whole reason this is not a snapshot.
//
// Two properties follow, both of which the old snapshot lacked:
//
//   - Calling it twice pays once. The second call settles zero further blocks,
//     so a retried transaction or a cron that double-fires adds nothing.
//   - Missing a payout costs nobody anything. Accrual continues whether or not
//     the owner calls, so paying a week late pays the week.
//
// Payload: {"start":0,"count":100}. start/count page the staker list for the
// case where paying everyone at once would run out of gas; count 0 means "to
// the end". Stakers sit in an array whose order changes when someone leaves, so
// a staker can still be MISSED by a paged run -- but missing one now only
// delays them, because their accrual is untouched and the next run pays it.
// Being paid twice is no longer possible: the first payment settles them.
//
// Rewards are credited as free (unstaked) balance, and come out of the owner's
// own balance.
//
//go:wasmexport distributeRewards
func DistributeRewards(payload *string) *string {
	assertInit()
	assertNotPaused()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Must be owner to distribute rewards")
	}

	var p DistributeRewardsPayload
	parsePayload(payload, &p)

	n := stakerCount()
	if n == 0 {
		sdk.Abort("No stakers")
	}
	if p.Start >= n {
		sdk.Abort("Start beyond staker count")
	}
	// A page is capped so the call can always be dry-run: see maxPayoutPage.
	// Asking for more is refused rather than quietly trimmed -- an operator who
	// requested 500 and silently got 100 would believe the sweep was finished.
	if p.Count > maxPayoutPage {
		sdk.Abort("Count exceeds the maximum page size of 100")
	}
	// Start < n is checked above, so n-p.Start cannot underflow and the
	// comparison cannot overflow on a pathological count.
	count := p.Count
	if count == 0 {
		count = maxPayoutPage
	}
	end := n
	if count < n-p.Start {
		end = p.Start + count
	}

	// The accumulator, the height and the denominator are the same for every
	// account in this call: read them once, not once per staker.
	now := accNow()
	height := blockHeight()
	denom := rewardDenominator()

	// Pass 1: settle each staker and take what is payable, so the owner's
	// balance is checked once against the whole bill.
	recipients := make([]string, 0, end-p.Start)
	amounts := make([]*big.Int, 0, end-p.Start)
	prunable := make([]string, 0, end-p.Start)
	// Exits this page completed on their stakers' behalf. Logged like any other
	// claim, so a consumer tracking locked balances sees the unlock whether the
	// staker asked for it or a payout finished it for them.
	freed := make([]string, 0, end-p.Start)
	freedAmounts := make([]*big.Int, 0, end-p.Start)
	freedPending := make([]*big.Int, 0, end-p.Start)
	total := new(big.Int)
	var skipped uint64
	for i := p.Start; i < end; i++ {
		account := stakerAt(i)
		if account == owner {
			// The owner cannot pay itself. Its stake still accrues against the
			// global accumulator, so if ownership ever moves, the former owner
			// is paid the backlog it earned while it held the contract.
			skipped++
			continue
		}
		out := settleAndTake(account, now, height, denom)
		reward := out.Paid
		if out.Released.Sign() != 0 {
			freed = append(freed, account)
			freedAmounts = append(freedAmounts, out.Released)
			freedPending = append(freedPending, out.Pending)
		}
		if out.Prunable {
			prunable = append(prunable, account)
		}
		if reward.Sign() == 0 {
			// Nothing whole has accrued yet at this stake and rate. The
			// remainder stays in acr| and carries forward -- it is not lost.
			skipped++
			continue
		}
		recipients = append(recipients, account)
		amounts = append(amounts, reward)
		total = safeAdd(total, reward)
	}
	// Completing an exit is work even when nothing was payable -- and it is
	// exactly the case for a row parked to be expensive, whose reward is far
	// below one token. Aborting on a zero total would roll that cleanup back and
	// leave the row in place forever, so a page that freed something succeeds.
	if total.Sign() == 0 && len(freed) == 0 {
		sdk.Abort("No rewards to distribute")
	}

	// Pass 2a: report the exits this page completed.
	for i, account := range freed {
		emitUnstakeClaimed(account, freedAmounts[i], freedPending[i])
	}

	// Pass 2: one debit from the pool, then credit each staker.
	//
	// The transfer log names the POOL as the source, not the owner, because
	// that is where the tokens came from: an indexer rebuilding balances from
	// these logs has to see the pool fall, or the owner's balance will drift.
	// A page may have freed exits without owing anything, in which case there is
	// no bill to settle.
	if total.Sign() != 0 {
		payFromPool(total)
		for i, account := range recipients {
			incBalance(account, amounts[i])
			emitTransfer(rewardPoolAddress, account, amounts[i])
		}
	}

	// Pass 3: drop anyone who is now square -- no stake, nothing unbonding and
	// nothing accrued. Done AFTER the loop because pruning swaps the last
	// staker into the freed slot, which would otherwise move the ground under
	// the iteration.
	for _, account := range prunable {
		removeStaker(account)
		clearAccrualIfEmpty(account)
	}

	// Pruning above may have shrunk the index, so re-read it: if this page ran
	// to the end there is nothing left to sweep.
	var next uint64
	if end < stakerCount() {
		next = end
	}
	emitRewardsDistributed(owner, p.Start, uint64(len(recipients)), skipped, next, uint64(len(freed)), total)
	return jsonResponse(SuccessResponse{Success: true})
}

// SetRewardRate sets the yield: Bps per rewardPeriodBlocks, of each staker's
// own stake. 1000 bps over a ~1 week period is 10% a week.
//
// Changing it is never retroactive. The accumulator folds in everything earned
// at the old rate first, so blocks already served keep the price they were
// served at. A rate of 0 stops accrual without touching what is already owed.
//
// FundRewards moves tokens from the owner's own balance into the reward pool.
// Rewards are paid from the pool and nowhere else, so this is what makes them
// payable at all.
//
// It spends the owner's UNLOCKED balance: tokens the owner has staked cannot be
// committed to the pool as well.
//
// The pool is held as the balance of the reserved address "reward_pool", so
// anyone can also top it up with a plain transfer to that address. This action
// exists for the owner's own funding because it checks the amount and leaves a
// rewardsFunded log an indexer can follow.
//
//go:wasmexport fundRewards
func FundRewards(payload *string) *string {
	assertInit()
	assertNotPaused()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}

	var p RewardPoolPayload
	parsePayload(payload, &p)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}

	decSpendable(owner, p.Amount)
	incBalance(rewardPoolAddress, p.Amount)

	pool := getRewardPool()
	emitTransfer(owner, rewardPoolAddress, p.Amount)
	emitRewardsFunded(owner, p.Amount, pool)
	return jsonResponse(SuccessResponse{Success: true})
}

// DefundRewards takes tokens back out of the pool and returns them to the
// owner.
//
// This is deliberate: the pool shows what the owner has set aside, and the
// owner can change its mind. It is a statement of intent, not an escrow, and
// the readme says so -- a staker reading rewardPool should know the owner can
// still withdraw it. What the pool DOES guarantee is that a payout cannot be
// starved by the owner staking its own balance, and that the runway is public.
//
//go:wasmexport defundRewards
func DefundRewards(payload *string) *string {
	assertInit()
	assertNotPaused()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}

	var p RewardPoolPayload
	parsePayload(payload, &p)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}
	if getRewardPool().Cmp(p.Amount) < 0 {
		sdk.Abort("Reward pool is short")
	}

	decBalance(rewardPoolAddress, p.Amount)
	incBalance(owner, p.Amount)

	pool := getRewardPool()
	emitTransfer(rewardPoolAddress, owner, p.Amount)
	emitRewardsDefunded(owner, p.Amount, pool)
	return jsonResponse(SuccessResponse{Success: true})
}

//go:wasmexport setRewardRate
func SetRewardRate(payload *string) *string {
	assertInit()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}

	var p SetRewardRatePayload
	parsePayload(payload, &p)
	if !p.HasBps {
		sdk.Abort("Bps required")
	}
	if p.Bps > bpsDenominator {
		sdk.Abort("Bps exceeds 10000")
	}

	previous := getRateBps()
	setRate(p.Bps)
	emitRewardRateChanged(owner, previous, p.Bps, getRewardPeriodBlocks())
	return jsonResponse(SuccessResponse{Success: true})
}

//go:wasmexport payRewards
func PayRewards(payload *string) *string {
	assertInit()
	assertNotPaused()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Must be owner to pay rewards")
	}

	var p PayRewardsPayload
	parsePayload(payload, &p)
	if len(p.Payouts) == 0 {
		sdk.Abort("No payouts")
	}
	if len(p.Payouts) > maxRewardRows {
		sdk.Abort("Too many payouts")
	}

	total := new(big.Int)
	for _, row := range p.Payouts {
		if row.To == "" {
			sdk.Abort("Recipient required")
		}
		validateAddress(row.To)
		if row.To == owner {
			sdk.Abort("Cannot pay rewards to the owner")
		}
		if row.Amount == nil || row.Amount.Sign() == 0 {
			sdk.Abort("Amount must be greater than 0")
		}
		total = safeAdd(total, row.Amount)
	}

	payFromPool(total)
	for _, row := range p.Payouts {
		incBalance(row.To, row.Amount)
		emitTransfer(rewardPoolAddress, row.To, row.Amount)
	}

	emitRewardsPaid(owner, uint64(len(p.Payouts)), total)
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Read-Only Queries
// ===================================

// StakeOf returns an account's staked, unbonding and spendable amounts.
// Payload: {"account":"hive:user"}
//
//go:wasmexport stakeOf
func StakeOf(payload *string) *string {
	assertInit()

	var p BalancePayload
	parsePayload(payload, &p)
	if p.Account == "" {
		sdk.Abort("Account required")
	}

	staked := getStaked(p.Account)
	entries := getUnbonding(p.Account)
	pending := pendingTotal(entries)
	locked := safeAdd(staked, pending)
	balance := getBalanceInternal(p.Account)
	available := new(big.Int).Sub(balance, locked)
	if available.Sign() < 0 {
		available = new(big.Int)
	}

	return jsonResponse(StakeResponse{
		Staked:    staked,
		Pending:   pending,
		Claimable: claimableTotal(entries, blockHeight()),
		Locked:    locked,
		Available: available,
		Balance:   balance,
		// What a payout would hand over right now, and the undivided numerator
		// behind it, so dust that has not yet reached one token is visible
		// rather than looking like nothing is accruing.
		Payable: payableView(p.Account),
		Accrued: accruedView(p.Account),
	})
}

// PendingUnstakes returns an account's unbonding queue, each entry with the
// block it unlocks at.
// Payload: {"account":"hive:user"}
//
//go:wasmexport pendingUnstakes
func PendingUnstakes(payload *string) *string {
	assertInit()

	var p BalancePayload
	parsePayload(payload, &p)
	if p.Account == "" {
		sdk.Abort("Account required")
	}

	height := blockHeight()
	entries := getUnbonding(p.Account)
	return jsonResponse(PendingUnstakesResponse{
		Entries:     entries,
		Total:       pendingTotal(entries),
		Claimable:   claimableTotal(entries, height),
		BlockHeight: height,
	})
}

// TotalStaked returns the total amount staked across all accounts.
//
//go:wasmexport totalStaked
func TotalStaked(_ *string) *string {
	assertInit()
	return jsonResponse(TotalStakedResponse{TotalStaked: getTotalStaked()})
}

// StakingInfo returns the staking configuration and totals.
//
//go:wasmexport stakingInfo
func StakingInfo(_ *string) *string {
	assertInit()
	return jsonResponse(StakingInfoResponse{
		TotalStaked:        getTotalStaked(),
		Stakers:            stakerCount(),
		UnstakeBlocks:      getUnstakeBlocks(),
		BlockHeight:        blockHeight(),
		RateBps:            getRateBps(),
		RewardPeriodBlocks: getRewardPeriodBlocks(),
		RewardPool:         getRewardPool(),
	})
}
