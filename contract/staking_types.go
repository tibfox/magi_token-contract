package main

// ===================================
// MAGI Token - Staking JSON Types
// ===================================
//
// Hand-written tinyjson marshalling, in the same shape the generated
// contract/types_tinyjson.go produces: every numeric value crosses the ABI as a
// decimal string (amounts can exceed 2^53, and the SDK consumers parse strings
// already). Inbound integers accept BOTH a JSON number and a decimal string, so
// {"bps":500} and {"bps":"500"} are the same call.

import (
	"magi_token/sdk"
	"math/big"
	"strconv"

	"github.com/CosmWasm/tinyjson/jlexer"
	"github.com/CosmWasm/tinyjson/jwriter"
)

// ===================================
// Payload Types (Input)
// ===================================

// StakePayload for the stake action: {"amount":"100"}
type StakePayload struct {
	Amount *big.Int
}

// UnstakePayload for the unstake action: {"amount":"100"}
type UnstakePayload struct {
	Amount *big.Int
}

// DistributeRewardsPayload for distributeRewards:
// {"bps":500,"start":0,"count":100}
// Count 0 means "every staker from start onwards".
type DistributeRewardsPayload struct {
	Start uint64
	Count uint64
}

// RewardPoolPayload for fundRewards and defundRewards: {"amount":"1000"}
type RewardPoolPayload struct {
	Amount *big.Int
}

// SetRewardRatePayload for setRewardRate: {"bps":1000}
//
// The yield, in basis points of each staker's own stake per
// rewardPeriodBlocks. 0 stops accrual without disturbing what is already owed.
// SetRewardRatePayload for setRewardRate.
//
// HasBps distinguishes an absent field from an explicit 0, because 0 is a
// LEGITIMATE rate (it stops accrual) and so cannot double as "not supplied".
// Without the flag, {} or a misspelled key switches accrual off and returns
// success -- and since a rate change is deliberately not retroactive, the blocks
// served in the meantime can never be paid back. The field name is easy to get
// wrong: init takes "rewardBps" and stakingInfo reports "rateBps".
type SetRewardRatePayload struct {
	Bps    uint64
	HasBps bool
}

// RewardRow is one receiver/amount pair of a payRewards batch.
type RewardRow struct {
	To     string
	Amount *big.Int
}

// PayRewardsPayload for payRewards:
// {"payouts":[{"to":"hive:alice","amount":"100"}, ...]}
type PayRewardsPayload struct {
	Payouts []RewardRow
}

// SetUnstakePeriodPayload for setUnstakePeriod: {"blocks":28800}
// HasBlocks separates an explicit 0 (instant unstaking) from an absent field.
type SetUnstakePeriodPayload struct {
	Blocks    uint64
	HasBlocks bool
}

// ===================================
// Response Types (Output)
// ===================================

// StakeResponse for the stakeOf query.
// Locked is what transfer/burn may not touch; Available is what they may.
type StakeResponse struct {
	Staked    *big.Int
	Pending   *big.Int
	Claimable *big.Int
	Locked    *big.Int
	Available *big.Int
	Balance   *big.Int
	// Payable is what a payout would hand over now; Accrued is the undivided
	// numerator behind it, in token*bps*blocks, so sub-token dust is visible.
	Payable *big.Int
	Accrued *big.Int
}

// TotalStakedResponse for the totalStaked query.
type TotalStakedResponse struct {
	TotalStaked *big.Int
}

// StakingInfoResponse for the stakingInfo query.
type StakingInfoResponse struct {
	TotalStaked        *big.Int
	Stakers            uint64
	UnstakeBlocks      uint64
	BlockHeight        uint64
	RateBps            uint64
	RewardPeriodBlocks uint64
	RewardPool         *big.Int
}

// PendingUnstakesResponse for the pendingUnstakes query.
type PendingUnstakesResponse struct {
	Entries     []unbondEntry
	Total       *big.Int
	Claimable   *big.Int
	BlockHeight uint64
}

// ===================================
// Input Helpers
// ===================================

// readObject walks a JSON object, calling fn for every key with the lexer
// positioned on that key's value.
func readObject(in *jlexer.Lexer, fn func(key string)) {
	isTopLevel := in.IsStart()
	if in.IsNull() {
		if isTopLevel {
			in.Consumed()
		}
		in.Skip()
		return
	}
	in.Delim('{')
	for !in.IsDelim('}') {
		key := in.UnsafeFieldName(false)
		in.WantColon()
		if in.IsNull() {
			in.Skip()
			in.WantComma()
			continue
		}
		fn(key)
		in.WantComma()
	}
	in.Delim('}')
	if isTopLevel {
		in.Consumed()
	}
}

// readUint64 reads an unsigned integer written either as a JSON number or as a
// decimal string. It aborts on anything else: the lexer's own Uint64 records a
// NON-FATAL error for garbage, which r.Error() does not report, so a bad field
// would otherwise be read as 0.
func readUint64(in *jlexer.Lexer) uint64 {
	raw := in.Raw()
	if in.Error() != nil {
		return 0
	}
	s := string(raw)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		sdk.Abort("Invalid number: " + s)
	}
	return v
}

// parsePayload decodes a required JSON payload, aborting on absent or invalid
// input, so every entrypoint reports the same two errors.
func parsePayload(payload *string, v interface{ UnmarshalTinyJSON(*jlexer.Lexer) }) {
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}
	r := jlexer.Lexer{Data: []byte(*payload)}
	v.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}
}

func (v *StakePayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "amount":
			v.Amount = parseBigInt(in.String())
		default:
			in.SkipRecursive()
		}
	})
}

func (v *UnstakePayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "amount":
			v.Amount = parseBigInt(in.String())
		default:
			in.SkipRecursive()
		}
	})
}

func (v *DistributeRewardsPayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "start":
			v.Start = readUint64(in)
		case "count":
			v.Count = readUint64(in)
		default:
			in.SkipRecursive()
		}
	})
}

func (v *RewardPoolPayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "amount":
			v.Amount = parseBigInt(in.String())
		default:
			in.SkipRecursive()
		}
	})
}

func (v *SetRewardRatePayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "bps":
			v.Bps = readUint64(in)
			v.HasBps = true
		default:
			in.SkipRecursive()
		}
	})
}

func (v *SetUnstakePeriodPayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "blocks":
			v.Blocks = readUint64(in)
			v.HasBlocks = true
		default:
			in.SkipRecursive()
		}
	})
}

// readRewardRows reads [{"to":"hive:alice","amount":"100"}, ...].
func readRewardRows(in *jlexer.Lexer) []RewardRow {
	rows := make([]RewardRow, 0, 8)
	in.Delim('[')
	for !in.IsDelim(']') {
		if in.Error() != nil {
			return rows
		}
		var row RewardRow
		readObject(in, func(key string) {
			switch key {
			case "to":
				row.To = string(in.String())
			case "amount":
				row.Amount = parseBigInt(in.String())
			default:
				in.SkipRecursive()
			}
		})
		rows = append(rows, row)
		in.WantComma()
	}
	in.Delim(']')
	return rows
}

func (v *PayRewardsPayload) UnmarshalTinyJSON(in *jlexer.Lexer) {
	readObject(in, func(key string) {
		switch key {
		case "payouts":
			v.Payouts = readRewardRows(in)
		default:
			in.SkipRecursive()
		}
	})
}

// ===================================
// Output Helpers
// ===================================

// writeBig writes a *big.Int as a quoted decimal string, nil as "0".
func writeBig(out *jwriter.Writer, v *big.Int) {
	if v == nil {
		out.String("0")
		return
	}
	out.String(v.String())
}

func (v StakeResponse) MarshalTinyJSON(out *jwriter.Writer) {
	out.RawString(`{"staked":`)
	writeBig(out, v.Staked)
	out.RawString(`,"pending":`)
	writeBig(out, v.Pending)
	out.RawString(`,"claimable":`)
	writeBig(out, v.Claimable)
	out.RawString(`,"locked":`)
	writeBig(out, v.Locked)
	out.RawString(`,"available":`)
	writeBig(out, v.Available)
	out.RawString(`,"balance":`)
	writeBig(out, v.Balance)
	out.RawString(`,"payable":`)
	writeBig(out, v.Payable)
	out.RawString(`,"accrued":`)
	writeBig(out, v.Accrued)
	out.RawByte('}')
}

func (v TotalStakedResponse) MarshalTinyJSON(out *jwriter.Writer) {
	out.RawString(`{"totalStaked":`)
	writeBig(out, v.TotalStaked)
	out.RawByte('}')
}

func (v StakingInfoResponse) MarshalTinyJSON(out *jwriter.Writer) {
	out.RawString(`{"totalStaked":`)
	writeBig(out, v.TotalStaked)
	out.RawString(`,"stakers":`)
	out.String(strconv.FormatUint(v.Stakers, 10))
	out.RawString(`,"unstakeBlocks":`)
	out.String(strconv.FormatUint(v.UnstakeBlocks, 10))
	out.RawString(`,"blockHeight":`)
	out.String(strconv.FormatUint(v.BlockHeight, 10))
	out.RawString(`,"rateBps":`)
	out.String(strconv.FormatUint(v.RateBps, 10))
	out.RawString(`,"rewardPeriodBlocks":`)
	out.String(strconv.FormatUint(v.RewardPeriodBlocks, 10))
	out.RawString(`,"rewardPool":`)
	writeBig(out, v.RewardPool)
	out.RawByte('}')
}

func (v PendingUnstakesResponse) MarshalTinyJSON(out *jwriter.Writer) {
	out.RawString(`{"entries":[`)
	for i, e := range v.Entries {
		if i > 0 {
			out.RawByte(',')
		}
		out.RawString(`{"amount":`)
		writeBig(out, e.Amount)
		out.RawString(`,"releaseBlock":`)
		out.String(strconv.FormatUint(e.ReleaseBlock, 10))
		out.RawString(`,"claimable":`)
		out.Bool(e.ReleaseBlock <= v.BlockHeight)
		out.RawByte('}')
	}
	out.RawString(`],"total":`)
	writeBig(out, v.Total)
	out.RawString(`,"claimable":`)
	writeBig(out, v.Claimable)
	out.RawString(`,"blockHeight":`)
	out.String(strconv.FormatUint(v.BlockHeight, 10))
	out.RawByte('}')
}
