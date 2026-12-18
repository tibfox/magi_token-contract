package main

import (
	"magi_token/sdk"
	"magi_token/tokencore"
	"math/big"

	"github.com/CosmWasm/tinyjson/jwriter"
)

// ===================================
// Internal Helper Functions
// ===================================

// ===================================
// Input Validation
// ===================================

// Maximum allowed lengths for user-controlled input fields.
const (
	maxAddressLen = 256
	maxNameLen    = 64
	maxSymbolLen  = 16
)

// validateAddress checks that an address is within length bounds and contains
// no pipe characters, which are used as state key delimiters.
func validateAddress(account string) {
	if len(account) > maxAddressLen {
		sdk.Abort("Address exceeds maximum length")
	}
	for i := 0; i < len(account); i++ {
		if account[i] == '|' {
			sdk.Abort("Invalid character in address")
		}
	}
}

// ===================================
// Safe Math Utilities
// ===================================

// safeAdd performs a + b addition with big.Int.
func safeAdd(a, b *big.Int) *big.Int {
	return new(big.Int).Add(a, b)
}

// safeSub performs a - b subtraction. Aborts execution if b > a.
func safeSub(a, b *big.Int) *big.Int {
	if b.Cmp(a) > 0 {
		sdk.Abort("safeSub underflow")
	}
	return new(big.Int).Sub(a, b)
}

// ===================================
// big.Int Parsing
// ===================================

// parseBigInt parses a decimal string into a *big.Int. Aborts on invalid input.
func parseBigInt(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		sdk.Abort("Invalid amount: not a valid integer")
	}
	if v.Sign() < 0 {
		sdk.Abort("Invalid amount: negative value")
	}
	return v
}

// ===================================
// Balance Management
// ===================================

// balanceKey returns the state key for an account's balance.
func balanceKey(account string) string {
	return "bal|" + account
}

// incBalance increments token balance of an address.
func incBalance(account string, amount *big.Int) {
	oldBal := getBalanceInternal(account)
	newBal := safeAdd(oldBal, amount)
	sdk.StateSetObject(balanceKey(account), string(bigIntToBytes(newBal)))
}

// decBalance decrements token balance of an address. Aborts if insufficient balance.
// It does NOT look at staking: every user-triggered debit must go through
// decSpendable (staking_internal.go), which refuses to spend locked tokens.
func decBalance(account string, amount *big.Int) {
	oldBal := getBalanceInternal(account)
	if oldBal.Cmp(amount) < 0 {
		sdk.Abort("Insufficient balance")
	}
	newBal := safeSub(oldBal, amount)
	sdk.StateSetObject(balanceKey(account), string(bigIntToBytes(newBal)))
}

// getBalanceInternal retrieves token balance of an address.
func getBalanceInternal(account string) *big.Int {
	bal := sdk.StateGetObject(balanceKey(account))
	if bal == nil || *bal == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*bal))
}

// ===================================
// Allowance Management
// ===================================

// allowanceKey returns the state key for an allowance (owner approves spender).
// allowanceKey is the contract's only TWO-field state key, which makes it the
// only one that can be split ambiguously: ("a|b","c") and ("a","b|c") name the
// same object. validateAddress bans '|' in every address that arrives in a
// PAYLOAD, but the allowance owner is the CALLER, which never passed through it,
// and the allowance query validated neither side. A caller carrying a '|' could
// therefore grant itself an allowance over a victim's balance and spend it.
//
// No caller the node currently produces contains '|' (Hive names are
// [a-z0-9.-] and a contract id is alphanumeric), so this was latent rather
// than live -- but the invariant is cited as a guarantee elsewhere in this
// contract, so it is enforced here, at the one place the key is built, rather
// than assumed.
// assertOwnerAddress refuses an owner the chain can never authenticate.
//
// validateAddress bans only '|' and over-length, so a bare name such as
// "tibfox" (the hive: prefix forgotten) used to be accepted. The node prefixes
// every required_auths entry with "hive:" before msg.caller is read, so a bare
// name can NEVER be a caller: setting one hands the contract to an identity
// that cannot sign. mint, pause, unpause and every reward control then abort
// for everybody, permanently -- and because changeOwner is allowed while
// paused, pausing first freezes every holder's balance with it. The reserved
// reward-pool address is the same trap, and additionally collides with the
// pool itself.
//
// sdk.VerifyAddress is the host's own classifier and is far stricter than
// anything worth reimplementing here: it checks the Hive name pattern and its
// 3..16 length, base58-checksums a contract id and its version byte, and is
// network-aware for EVM, BTC and Dash DIDs. It costs a quarter of an RC, paid
// once per ownership change.
func assertOwnerAddress(account string) {
	if account == rewardPoolAddress {
		sdk.Abort("Owner cannot be the reward pool address")
	}
	// A user (hive/evm/btc/dash) or another contract may own this one; a
	// "system" or "unknown" address cannot sign a call, so it would brick it.
	switch sdk.VerifyAddress(account) {
	case "user:hive", "user:evm", "user:btc", "user:dash", "contract":
		return
	}
	sdk.Abort("Owner must be a valid hive, EVM, BTC, Dash or contract address")
}

func allowanceKey(owner, spender string) string {
	validateAddress(owner)
	validateAddress(spender)
	return "alw|" + owner + "|" + spender
}

// getAllowanceInternal retrieves the allowance for a spender on owner's tokens.
func getAllowanceInternal(owner, spender string) *big.Int {
	alw := sdk.StateGetObject(allowanceKey(owner, spender))
	if alw == nil || *alw == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*alw))
}

// setAllowanceInternal sets the allowance for a spender on owner's tokens.
func setAllowanceInternal(owner, spender string, amount *big.Int) {
	sdk.StateSetObject(allowanceKey(owner, spender), string(bigIntToBytes(amount)))
}

// ===================================
// Token Properties (from state)
// ===================================

// getTokenName retrieves the token name from state.
func getTokenName() string {
	n := sdk.StateGetObject("token_name")
	if n == nil {
		return ""
	}
	return *n
}

// getTokenSymbol retrieves the token symbol from state.
func getTokenSymbol() string {
	s := sdk.StateGetObject("token_symbol")
	if s == nil {
		return ""
	}
	return *s
}

// getTokenDecimals retrieves the token decimals from state.
func getTokenDecimals() uint8 {
	d := sdk.StateGetObject("token_decimals")
	if d == nil {
		return 0
	}
	return tokencore.DecodeDecimals(*d)
}

// getMaxSupply retrieves the max supply from state.
func getMaxSupply() *big.Int {
	m := sdk.StateGetObject("token_max_supply")
	if m == nil || *m == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*m))
}

// ===================================
// Supply Management
// ===================================

// getSupply retrieves the current total supply.
func getSupply() *big.Int {
	s := sdk.StateGetObject("supply")
	if s == nil || *s == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*s))
}

// setSupply sets the total supply.
func setSupply(amount *big.Int) {
	sdk.StateSetObject("supply", string(bigIntToBytes(amount)))
}

// ===================================
// Mint Policy
// ===================================
//
// "supply" is what is in circulation now, so burning lowers it and the burned
// amount becomes mintable again. A deployment can instead opt into FINAL burns
// at init, which caps the cumulative amount ever minted ("minted") rather than
// the circulating amount: then a burn destroys the right to mint that amount
// again, permanently.
//
// The flag is written at init and never again: a cap that the owner can lift
// later is not a cap. "minted" is maintained either way, so the cumulative
// figure is always honest.

// getMinted retrieves the cumulative amount ever minted.
func getMinted() *big.Int {
	m := sdk.StateGetObject("minted")
	if m == nil || *m == "" {
		return new(big.Int)
	}
	return bytesToBigInt([]byte(*m))
}

// setMinted sets the cumulative amount ever minted. It never decreases.
func setMinted(amount *big.Int) {
	sdk.StateSetObject("minted", string(bigIntToBytes(amount)))
}

// burnIsFinal reports whether burning permanently gives up the right to mint
// that amount again.
func burnIsFinal() bool {
	f := sdk.StateGetObject("burn_final")
	if f == nil {
		return false
	}
	return *f == "1"
}

// mintableRemaining is how much mint would still accept: against cumulative
// minted when burns are final, against circulating supply otherwise.
func mintableRemaining() *big.Int {
	used := getSupply()
	if burnIsFinal() {
		used = getMinted()
	}
	max := getMaxSupply()
	if used.Cmp(max) >= 0 {
		return new(big.Int)
	}
	return new(big.Int).Sub(max, used)
}

// ===================================
// big.Int <-> []byte Helper
// ===================================

// bigIntToBytes serializes a *big.Int to bytes (big-endian unsigned).
// Returns [0] for zero values.
func bigIntToBytes(val *big.Int) []byte {
	b := val.Bytes()
	if len(b) == 0 {
		return []byte{0}
	}
	return b
}

// bytesToBigInt deserializes bytes (big-endian unsigned) to a *big.Int.
func bytesToBigInt(b []byte) *big.Int {
	return new(big.Int).SetBytes(b)
}

// ===================================
// JSON Response Helper
// ===================================

func jsonResponse(marshaler interface{ MarshalTinyJSON(*jwriter.Writer) }) *string {
	w := jwriter.Writer{}
	marshaler.MarshalTinyJSON(&w)
	if w.Error != nil {
		sdk.Abort("JSON marshal error")
	}
	result := string(w.Buffer.BuildBytes())
	return &result
}
