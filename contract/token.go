package main

import (
	"magi_token/sdk"
	"magi_token/tokencore"
	"math/big"
	"strconv"

	"github.com/CosmWasm/tinyjson/jlexer"
)

// ===================================
// MAGI Token - Exported WASM Functions
// ===================================

// ===================================
// Initialization
// ===================================

// Init initializes the token contract.
// Can only be called once by the contract owner (deployment account).
// Payload: {"name": "Token Name", "symbol": "TKN", "decimals": 3, "maxSupply": "1000000000", "unstakeBlocks": 28800, "burnIsFinal": false}
// unstakeBlocks is optional and sets how long unstaking takes (default 28800,
// ~24h at 3s blocks).
// burnIsFinal is optional and cannot be changed afterwards: false (default)
// caps the CIRCULATING supply, so burned tokens can be minted again; true caps
// the cumulative amount ever minted, so a burn gives up that right for good.
//
//go:wasmexport init
func Init(payload *string) *string {
	if isInit() {
		sdk.Abort("Already initialized")
	}

	// Only contract owner can initialize
	owner := sdk.GetEnvKey("contract.owner")
	caller := sdk.ActiveCaller()
	// TOKEN-01: nil-check both owner and caller before any dereference.
	if msg, ok := tokencore.CheckInitAuth(owner, caller); !ok {
		sdk.Abort(msg)
	}

	// Parse payload
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}
	var p InitPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	// Validate payload
	if p.Name == "" {
		sdk.Abort("Name required")
	}
	if len(p.Name) > maxNameLen {
		sdk.Abort("Name exceeds maximum length")
	}
	if p.Symbol == "" {
		sdk.Abort("Symbol required")
	}
	if len(p.Symbol) > maxSymbolLen {
		sdk.Abort("Symbol exceeds maximum length")
	}
	if p.MaxSupply == nil || p.MaxSupply.Sign() == 0 {
		sdk.Abort("MaxSupply must be greater than 0")
	}
	// decimals is immutable and has no setter, so a typo in the key name used to
	// mint a permanent 0-decimal token whose every amount is off by a factor of
	// 10^decimals against what wallets expect. 0 is a legitimate value, so
	// absence needs its own flag -- every sibling required field (name, symbol,
	// maxSupply) already aborts when missing.
	if !p.HasDecimals {
		sdk.Abort("Decimals required")
	}
	if p.Decimals > 18 {
		sdk.Abort("decimals must be <= 18")
	}
	// An explicit 0 is ambiguous: setUnstakePeriod reads it as INSTANT unbonding,
	// while init used to read it as "use the default". Guessing either way
	// silently gives some deployer the opposite of what they asked for, and
	// instant unbonding is a security property to lose by accident, so refuse it
	// and say which to use.
	if p.HasUnstakeBlocks && p.UnstakeBlocks == 0 {
		sdk.Abort("unstakeBlocks: omit the field for the default, or call setUnstakePeriod for an instant exit")
	}
	if p.UnstakeBlocks > maxUnstakeBlocks {
		sdk.Abort("unstakeBlocks exceeds maximum")
	}
	if p.RewardBps > bpsDenominator {
		sdk.Abort("rewardBps exceeds 10000")
	}
	if p.RewardPeriodBlocks > maxRewardPeriodBlocks {
		sdk.Abort("rewardPeriodBlocks exceeds maximum")
	}

	// Store token properties
	sdk.StateSetObject("token_name", p.Name)
	sdk.StateSetObject("token_symbol", p.Symbol)
	sdk.StateSetObject("token_decimals", tokencore.EncodeDecimals(p.Decimals))
	sdk.StateSetObject("token_max_supply", string(bigIntToBytes(p.MaxSupply)))

	// Initialize contract state
	sdk.StateSetObject("isInit", "1")
	sdk.StateSetObject("supply", string(bigIntToBytes(new(big.Int))))
	sdk.StateSetObject("owner", *owner)
	// Only an explicit period is stored and logged: leaving the key unset is
	// what makes getUnstakeBlocks return the default, and keeps init's state
	// writes and init log (and so its RC) exactly as they were before staking.
	if p.UnstakeBlocks > 0 {
		setUnstakeBlocks(p.UnstakeBlocks)
	}
	// Likewise, the default mint policy writes nothing.
	if p.BurnIsFinal {
		sdk.StateSetObject("burn_final", "1")
	}
	// The reward period is the denominator every accrual has been measured in
	// since this block, so it is written once here and never again: there is no
	// setter for it. Leaving it unset means defaultRewardPeriodBlocks.
	if p.RewardPeriodBlocks > 0 {
		sdk.StateSetObject(rewardPeriodKey, strconv.FormatUint(p.RewardPeriodBlocks, 10))
	}
	// A starting rate is optional. setRate stamps the accumulator with this
	// block, so no stake can accrue for blocks before the token existed.
	if p.RewardBps > 0 {
		setRate(p.RewardBps)
	}

	emitInit(*owner, p.Name, p.Symbol, int(p.Decimals), p.MaxSupply)
	if p.UnstakeBlocks > 0 {
		emitUnstakePeriodChanged(*owner, defaultUnstakeBlocks, p.UnstakeBlocks)
	}
	if p.RewardBps > 0 {
		emitRewardRateChanged(*owner, 0, p.RewardBps, getRewardPeriodBlocks())
	}
	if p.BurnIsFinal {
		emitBurnPolicy(*owner, true)
	}
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Token Supply Actions
// ===================================

// Mint creates new tokens and assigns them to the owner.
// Payload: {"amount": "1000"}
// Only the owner can mint tokens.
//
// What maxSupply caps depends on the deployment's burnIsFinal flag: the
// circulating supply (burned tokens can be re-minted) or the cumulative amount
// ever minted (they cannot). The cumulative counter is kept either way.
//
//go:wasmexport mint
func Mint(payload *string) *string {
	assertInit()
	assertNotPaused()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Must be owner to mint")
	}
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p MintPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}
	supply := getSupply()
	newSupply := safeAdd(supply, p.Amount)
	newMinted := safeAdd(getMinted(), p.Amount)
	if burnIsFinal() {
		// Cumulative: a burn does not give the amount back.
		if newMinted.Cmp(getMaxSupply()) > 0 {
			sdk.Abort("Exceeded max supply")
		}
	} else if newSupply.Cmp(getMaxSupply()) > 0 {
		sdk.Abort("Exceeded max supply")
	}
	setSupply(newSupply)
	setMinted(newMinted)
	incBalance(owner, p.Amount)
	emitTransfer("", owner, p.Amount) // ERC-20: mint is transfer from zero address
	return jsonResponse(SuccessResponse{Success: true})
}

// Burn destroys tokens from the caller's balance.
// Payload: {"amount": "500"}
//
//go:wasmexport burn
func Burn(payload *string) *string {
	assertInit()
	assertNotPaused()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p BurnPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}
	caller := sdk.RequireActiveCaller()
	decSpendable(caller, p.Amount)
	supply := getSupply()
	newSupply := safeSub(supply, p.Amount)
	setSupply(newSupply)
	emitTransfer(caller, "", p.Amount) // ERC-20: burn is transfer to zero address
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Token Transfer Actions
// ===================================

// Transfer moves tokens from caller to recipient.
// Payload: {"to": "hive:recipient", "amount": "100"}
//
//go:wasmexport transfer
func Transfer(payload *string) *string {
	assertInit()
	assertNotPaused()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p TransferPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.To == "" {
		sdk.Abort("Recipient required")
	}
	validateAddress(p.To)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}

	caller := sdk.RequireActiveCaller()
	from := caller

	if from == p.To {
		sdk.Abort("Cannot transfer to self")
	}

	decSpendable(from, p.Amount)
	incBalance(p.To, p.Amount)
	emitTransfer(from, p.To, p.Amount)
	return jsonResponse(SuccessResponse{Success: true})
}

// TransferFrom moves tokens from one address to another using allowance.
// Payload: {"from": "hive:owner", "to": "hive:recipient", "amount": "100"}
// Caller must have sufficient allowance from 'from' address.
//
//go:wasmexport transferFrom
func TransferFrom(payload *string) *string {
	assertInit()
	assertNotPaused()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p TransferFromPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.From == "" {
		sdk.Abort("From address required")
	}
	validateAddress(p.From)
	if p.To == "" {
		sdk.Abort("To address required")
	}
	validateAddress(p.To)
	if p.Amount == nil || p.Amount.Sign() == 0 {
		sdk.Abort("Amount must be greater than 0")
	}

	caller := sdk.RequireActiveCaller()
	spender := caller

	if p.From == p.To {
		sdk.Abort("Cannot transfer to same address")
	}

	// Check and deduct allowance
	allowance := getAllowanceInternal(p.From, spender)
	if allowance.Cmp(p.Amount) < 0 {
		sdk.Abort("Insufficient allowance")
	}
	newAllowance := safeSub(allowance, p.Amount)
	setAllowanceInternal(p.From, spender, newAllowance)
	emitApproval(p.From, spender, newAllowance)

	// Transfer tokens
	decSpendable(p.From, p.Amount)
	incBalance(p.To, p.Amount)
	emitTransfer(p.From, p.To, p.Amount)
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Allowance Actions
// ===================================

// Approve sets the allowance for a spender to spend caller's tokens.
// Payload: {"spender": "hive:spender", "amount": "100"}
//
//go:wasmexport approve
func Approve(payload *string) *string {
	assertInit()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p ApprovePayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Spender == "" {
		sdk.Abort("Spender required")
	}
	validateAddress(p.Spender)

	caller := sdk.RequireActiveCaller()
	owner := caller

	if owner == p.Spender {
		sdk.Abort("Cannot approve self")
	}

	// An ABSENT amount is not a zero amount. Defaulting it made a revoke that
	// dropped or misnamed the field return success with the allowance fully
	// intact, and made approve silently wipe an existing grant. An explicit
	// "0" still works and is still the way to revoke.
	if p.Amount == nil {
		sdk.Abort("Amount required")
	}

	setAllowanceInternal(owner, p.Spender, p.Amount)
	emitApproval(owner, p.Spender, p.Amount)
	return jsonResponse(SuccessResponse{Success: true})
}

// IncreaseAllowance atomically increases the allowance for a spender.
// This is to prevent race conditions.
// Payload: {"spender": "hive:spender", "amount": "100"}
//
//go:wasmexport increaseAllowance
func IncreaseAllowance(payload *string) *string {
	assertInit()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p AllowancePayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Spender == "" {
		sdk.Abort("Spender required")
	}
	validateAddress(p.Spender)

	caller := sdk.RequireActiveCaller()
	owner := caller

	if owner == p.Spender {
		sdk.Abort("Cannot approve self")
	}

	// An ABSENT amount is not a zero amount. Defaulting it made a revoke that
	// dropped or misnamed the field return success with the allowance fully
	// intact, and made approve silently wipe an existing grant. An explicit
	// "0" still works and is still the way to revoke.
	if p.Amount == nil {
		sdk.Abort("Amount required")
	}

	currentAllowance := getAllowanceInternal(owner, p.Spender)
	newAllowance := safeAdd(currentAllowance, p.Amount)
	setAllowanceInternal(owner, p.Spender, newAllowance)
	emitApproval(owner, p.Spender, newAllowance)
	return jsonResponse(SuccessResponse{Success: true})
}

// DecreaseAllowance atomically decreases the allowance for a spender.
// This is to prevent race conditions.
// Payload: {"spender": "hive:spender", "amount": "100"}
//
//go:wasmexport decreaseAllowance
func DecreaseAllowance(payload *string) *string {
	assertInit()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p AllowancePayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Spender == "" {
		sdk.Abort("Spender required")
	}
	validateAddress(p.Spender)

	caller := sdk.RequireActiveCaller()
	owner := caller

	if owner == p.Spender {
		sdk.Abort("Cannot approve self")
	}

	// An ABSENT amount is not a zero amount. Defaulting it made a revoke that
	// dropped or misnamed the field return success with the allowance fully
	// intact, and made approve silently wipe an existing grant. An explicit
	// "0" still works and is still the way to revoke.
	if p.Amount == nil {
		sdk.Abort("Amount required")
	}

	currentAllowance := getAllowanceInternal(owner, p.Spender)
	if currentAllowance.Cmp(p.Amount) < 0 {
		sdk.Abort("Decreased allowance below zero")
	}
	newAllowance := safeSub(currentAllowance, p.Amount)
	setAllowanceInternal(owner, p.Spender, newAllowance)
	emitApproval(owner, p.Spender, newAllowance)
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Contract Management Actions
// ===================================

// ChangeOwner transfers contract ownership to a new address.
// Payload: {"newOwner": "hive:newowner"}
//
//go:wasmexport changeOwner
func ChangeOwner(payload *string) *string {
	assertInit()
	previousOwner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p ChangeOwnerPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.NewOwner == "" {
		sdk.Abort("New owner required")
	}
	validateAddress(p.NewOwner)
	assertOwnerAddress(p.NewOwner)

	sdk.StateSetObject("owner", p.NewOwner)
	emitOwnerChange(previousOwner, p.NewOwner)
	return jsonResponse(SuccessResponse{Success: true})
}

// Pause pauses all token transfers. Only owner can pause.
//
//go:wasmexport pause
func Pause(_ *string) *string {
	assertInit()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}
	if isPaused() {
		sdk.Abort("Already paused")
	}
	sdk.StateSetObject("paused", "1")
	emitPaused(owner)
	return jsonResponse(SuccessResponse{Success: true})
}

// Unpause unpauses all token transfers. Only owner can unpause.
//
//go:wasmexport unpause
func Unpause(_ *string) *string {
	assertInit()
	owner, isOwner := getOwner()
	if !isOwner {
		sdk.Abort("Not owner")
	}
	if !isPaused() {
		sdk.Abort("Not paused")
	}
	sdk.StateSetObject("paused", "0")
	emitUnpaused(owner)
	return jsonResponse(SuccessResponse{Success: true})
}

// ===================================
// Read-Only Queries
// ===================================

// BalanceOf returns the token balance of an address.
// Payload: {"account": "hive:user"}
//
//go:wasmexport balanceOf
func BalanceOf(payload *string) *string {
	assertInit()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p BalancePayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Account == "" {
		sdk.Abort("Account required")
	}

	bal := getBalanceInternal(p.Account)
	return jsonResponse(BalanceResponse{Balance: bal})
}

// TotalSupply returns the current total supply.
//
//go:wasmexport totalSupply
func TotalSupply(_ *string) *string {
	assertInit()
	supply := getSupply()
	return jsonResponse(SupplyResponse{TotalSupply: supply})
}

// SupplyInfo returns the supply figures and the mint policy, which is what a
// wallet needs to show "x of y minted": totalSupply alone cannot say how much
// is still mintable once anything has been burned.
//
//go:wasmexport supplyInfo
func SupplyInfo(_ *string) *string {
	assertInit()
	return jsonResponse(SupplyInfoResponse{
		TotalSupply: getSupply(),
		Minted:      getMinted(),
		MaxSupply:   getMaxSupply(),
		Mintable:    mintableRemaining(),
		BurnIsFinal: burnIsFinal(),
	})
}

// GetOwnerExport returns the current contract owner.
//
//go:wasmexport getOwner
func GetOwnerExport(_ *string) *string {
	assertInit()
	owner, _ := getOwner()
	return jsonResponse(OwnerResponse{Owner: owner})
}

// Allowance returns the allowance for a spender on owner's tokens.
// Payload: {"owner": "hive:owner", "spender": "hive:spender"}
//
//go:wasmexport allowance
func Allowance(payload *string) *string {
	assertInit()
	if payload == nil || *payload == "" {
		sdk.Abort("Payload required")
	}

	var p AllowanceQueryPayload
	r := jlexer.Lexer{Data: []byte(*payload)}
	p.UnmarshalTinyJSON(&r)
	if r.Error() != nil {
		sdk.Abort("Invalid payload")
	}

	if p.Owner == "" {
		sdk.Abort("Owner required")
	}
	if p.Spender == "" {
		sdk.Abort("Spender required")
	}

	alw := getAllowanceInternal(p.Owner, p.Spender)
	return jsonResponse(AllowanceResponse{Allowance: alw})
}

// GetInfo returns token metadata.
//
//go:wasmexport getInfo
func GetInfo(_ *string) *string {
	assertInit()
	return jsonResponse(InfoResponse{
		Name:      getTokenName(),
		Symbol:    getTokenSymbol(),
		Decimals:  strconv.Itoa(int(getTokenDecimals())),
		MaxSupply: getMaxSupply(),
	})
}

// IsPausedExport returns whether the contract is paused.
//
//go:wasmexport isPaused
func IsPausedExport(_ *string) *string {
	assertInit()
	return jsonResponse(PausedResponse{Paused: isPaused()})
}
