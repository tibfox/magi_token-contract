package main

// ===================================
// MAGI Token - Reward Accrual
// ===================================
//
// Rewards are earned per BLOCK, not handed out by snapshot. The owner sets a
// rate and the contract works out what each staker is owed for the blocks their
// tokens were actually staked. That is what makes the three awkward cases come
// out right:
//
//   - A staker who leaves mid-period keeps what they earned up to the moment
//     they left, and is paid it on the next payout.
//   - Skipping a payout accrues. Pay a week late and a week is what comes out,
//     because the accumulator advanced whether or not anyone called.
//   - A staker who arrives one block before the payout earns one block, not a
//     whole period.
//
// It also makes the payout IDEMPOTENT within a block: a second call settles
// zero further blocks, so a retried transaction pays nothing twice.
//
// # How
//
// Settling every staker whenever the rate changes would be O(stakers), so the
// rate-time is kept in ONE global accumulator and each staker holds a
// checkpoint into it:
//
//	acc        = SUM over rate epochs of (rateBps * blocks elapsed)
//	accNow()   = acc + rateBps * (height - accBlock)
//	acc|<a>    = "<ck>:<acr>" -- acc as it stood when <a> was last settled,
//	             and <a>'s accrued reward NUMERATOR in token*bps*blocks

//
// Settling an account is then
//
//	acr += staked * (accNow() - ck);  ck = accNow()
//
// which is exact for any sequence of rate changes, because the difference of
// two accumulator readings is the rate-time between them however the rate moved
// in between. Changing the rate is O(1): fold the elapsed blocks into acc and
// store the new rate.
//
// The reward itself is the numerator divided by
//
//	D = bpsDenominator * rewardPeriodBlocks
//
// and a payout keeps the REMAINDER in acr rather than discarding it, so a stake
// too small to earn a whole unit this run is not robbed of it: the dust carries
// forward until it reaches one unit. Nothing is ever rounded away.
//
// rewardPeriodBlocks is fixed at init and cannot change, because it is the
// denominator the accumulator has been measured in since genesis; the owner
// changes the YIELD by changing rateBps.

import (
	"magi_token/sdk"
	"math/big"
	"strconv"
	"strings"
)

// ===================================
// Rate and Accumulator
// ===================================

func getRateBps() uint64 {
	v := sdk.StateGetObject(rateBpsKey)
	if v == nil || *v == "" {
		return 0
	}
	n, err := strconv.ParseUint(*v, 10, 64)
	if err != nil {
		sdk.Abort("Corrupt reward rate")
	}
	return n
}

func getRewardPeriodBlocks() uint64 {
	v := sdk.StateGetObject(rewardPeriodKey)
	if v == nil || *v == "" {
		return defaultRewardPeriodBlocks
	}
	n, err := strconv.ParseUint(*v, 10, 64)
	if err != nil || n == 0 {
		sdk.Abort("Corrupt reward period")
	}
	return n
}

func getAcc() *big.Int {
	v := sdk.StateGetObject(accKey)
	if v == nil || *v == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*v))
}

func getAccBlock() uint64 {
	v := sdk.StateGetObject(accBlockKey)
	if v == nil || *v == "" {
		return 0
	}
	n, err := strconv.ParseUint(*v, 10, 64)
	if err != nil {
		sdk.Abort("Corrupt accumulator block")
	}
	return n
}

// accNow is the accumulator brought forward to this block. It is a pure read:
// the stored acc only moves when the rate changes.
func accNow() *big.Int {
	acc := getAcc()
	rate := getRateBps()
	if rate == 0 {
		return acc
	}
	last := getAccBlock()
	h := blockHeight()
	if h <= last {
		return acc
	}
	elapsed := new(big.Int).SetUint64(h - last)
	return safeAdd(acc, new(big.Int).Mul(new(big.Int).SetUint64(rate), elapsed))
}

// setRate folds everything earned at the old rate into acc before the new rate
// starts counting, so no staker's accrual is re-priced retroactively.
func setRate(bps uint64) {
	sdk.StateSetObject(accKey, string(bigIntToBytes(accNow())))
	sdk.StateSetObject(accBlockKey, strconv.FormatUint(blockHeight(), 10))
	sdk.StateSetObject(rateBpsKey, strconv.FormatUint(bps, 10))
}

// ===================================
// Per-Account Accrual
// ===================================

// An account's accrual lives in ONE state object, "<ck>:<acr>", because a
// payout reads and rewrites both for every staker it touches and each host call
// is the most expensive thing in that loop. Two keys meant two reads and two
// writes per head; this is one of each.
func getAccrual(account string) (ck, acr *big.Int) {
	v := sdk.StateGetObject(accrualKey(account))
	if v == nil || *v == "" {
		return new(big.Int), new(big.Int)
	}
	sep := strings.IndexByte(*v, ':')
	if sep < 0 {
		sdk.Abort("Corrupt accrual record")
	}
	return parseBigInt((*v)[:sep]), parseBigInt((*v)[sep+1:])
}

func setAccrual(account string, ck, acr *big.Int) {
	if ck.Sign() == 0 && acr.Sign() == 0 {
		sdk.StateDeleteObject(accrualKey(account))
		return
	}
	sdk.StateSetObject(accrualKey(account), ck.String()+":"+acr.String())
}

// getAccrued is the accrued numerator alone, for callers that do not need the
// checkpoint.
func getAccrued(account string) *big.Int {
	_, acr := getAccrual(account)
	return acr
}

// settle brings an account's accrual up to this block. EVERY entrypoint that
// changes what an account has staked calls this FIRST, so the blocks already
// served are banked at the stake that served them.
//
// It is idempotent within a block: called twice, the second call adds nothing.
func settle(account string) {
	now := accNow()
	h := blockHeight()
	ck, acr := getAccrual(account)

	if staked := getStaked(account); staked.Sign() > 0 && now.Cmp(ck) > 0 {
		acr = safeAdd(acr, new(big.Int).Mul(staked, new(big.Int).Sub(now, ck)))
	}

	// An unbonding amount goes on earning until its tokens unlock, so each
	// entry carries the reward for its whole delay, priced when the unstake was
	// requested. Hand it over once that block is reached.
	entries := getUnbonding(account)
	matured := false
	for i := range entries {
		if entries[i].Reward.Sign() > 0 && entries[i].ReleaseBlock <= h {
			acr = safeAdd(acr, entries[i].Reward)
			entries[i].Reward = new(big.Int)
			matured = true
		}
	}
	if matured {
		setUnbonding(account, entries)
	}

	setAccrual(account, now, acr)
}

// unbondReward prices the whole unbonding window at the rate in force now.
//
// The alternative -- leaving it to accrue block by block -- would need the
// accumulator read at the release block, a block that has not happened yet; and
// the difference between two accumulator readings cannot be split back out once
// the rate has moved. Pricing it at the moment of exit is exact, needs no
// future reads, and gives the leaver the rate they were offered when they
// chose to leave. It is paid out at the release block, not before.
func unbondReward(amount *big.Int, delayBlocks uint64) *big.Int {
	rate := getRateBps()
	if rate == 0 || delayBlocks == 0 || amount.Sign() == 0 {
		return new(big.Int)
	}
	rateTime := new(big.Int).Mul(new(big.Int).SetUint64(rate), new(big.Int).SetUint64(delayBlocks))
	return new(big.Int).Mul(amount, rateTime)
}

// ===================================
// Turning Accrual Into Tokens
// ===================================

// rewardDenominator converts the token*bps*blocks numerator into tokens.
func rewardDenominator() *big.Int {
	return new(big.Int).Mul(
		new(big.Int).SetUint64(bpsDenominator),
		new(big.Int).SetUint64(getRewardPeriodBlocks()),
	)
}

// payableOf is what an account would be paid right now, WITHOUT settling: use
// it for queries. A payout settles first and then reads this.
func payableOf(account string) *big.Int {
	return new(big.Int).Div(getAccrued(account), rewardDenominator())
}

// settleAndTake settles an account and removes its payable tokens in ONE pass, for the payout loop.
//
// Done separately they read the same four keys twice and write the accrual
// twice, and then pruneStaker reads three of them a third time. Over a few
// hundred stakers those are the most expensive host calls in the contract, so
// the payout path reads each piece of state once and reports back whether the
// account can be dropped from the set.
func settleAndTake(account string, now *big.Int, h uint64, denom *big.Int) (paid *big.Int, prunable bool) {
	ck, acr := getAccrual(account)
	staked := getStaked(account)

	if staked.Sign() > 0 && now.Cmp(ck) > 0 {
		acr = safeAdd(acr, new(big.Int).Mul(staked, new(big.Int).Sub(now, ck)))
	}

	entries := getUnbonding(account)
	matured := false
	for i := range entries {
		if entries[i].Reward.Sign() > 0 && entries[i].ReleaseBlock <= h {
			acr = safeAdd(acr, entries[i].Reward)
			entries[i].Reward = new(big.Int)
			matured = true
		}
	}
	if matured {
		setUnbonding(account, entries)
	}

	paid = new(big.Int).Div(acr, denom)
	if paid.Sign() != 0 {
		// Keep the remainder: dust carries forward rather than being dropped.
		acr = new(big.Int).Sub(acr, new(big.Int).Mul(paid, denom))
	}
	setAccrual(account, now, acr)

	// Same test as pruneStaker, from the values already in hand.
	prunable = staked.Sign() == 0 && len(entries) == 0 && acr.Cmp(denom) < 0
	return paid, prunable
}

// accruedView reports an account's accrual as if settled to this block, for
// queries, without writing anything.
func accruedView(account string) *big.Int {
	ck, acr := getAccrual(account)
	now := accNow()
	if staked := getStaked(account); staked.Sign() > 0 && now.Cmp(ck) > 0 {
		acr = safeAdd(acr, new(big.Int).Mul(staked, new(big.Int).Sub(now, ck)))
	}
	h := blockHeight()
	for _, e := range getUnbonding(account) {
		if e.Reward.Sign() > 0 && e.ReleaseBlock <= h {
			acr = safeAdd(acr, e.Reward)
		}
	}
	return acr
}

// payableView is accruedView in tokens: what a payout would hand over now.
func payableView(account string) *big.Int {
	return new(big.Int).Div(accruedView(account), rewardDenominator())
}
