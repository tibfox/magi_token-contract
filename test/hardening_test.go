package contract_test

import (
	"testing"
)

// ===================================
// Hardening Tests
// ===================================
//
// Four defects found by an audit of the pre-existing token surface, all of the
// same shape: an input the contract accepted silently and could never undo.
// Each is pinned here so a regression cannot ship green again.

// A valid Magi contract id: "vsc1" plus 34 base58 characters carrying a
// checksum and a 0x1a version byte. sdk.VerifyAddress checks all of that, which
// is why the test harness's own ContractID ("vsctestcontract") is NOT a valid
// owner and this real testnet id is.
const realContractAddr = "contract:vsc1BVwdYkCEUFS9hdd6sGdwKSSM7ft3SV9Av6"

// An owner the chain can never authenticate must be refused.
//
// The node prefixes every required_auths entry with "hive:" before msg.caller is
// read, so a bare name can never BE a caller. Handing ownership to one used to
// succeed and lock every owner action out permanently -- and since changeOwner
// is allowed while paused, pausing first froze every holder's balance with it.
func TestHardening_ChangeOwnerRejectsUnsignableOwners(t *testing.T) {
	ct := stakingSetup(t)

	for _, bad := range []string{
		"tibfox",           // the hive: prefix forgotten -- the realistic typo
		"reward_pool",      // the reserved pool address
		" ",                // whitespace
		"did:nobody",       // not a DID the host recognises
		"system:treasury",  // cannot sign a contract call
		"hive:ab",          // under the 3-character minimum
		"hive:TIBFOX",      // uppercase is not a Hive name
		"hive:has spaces",  // not a Hive name
		"contract:vsc1bad", // not a checksummed contract id
		"0",
	} {
		CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"`+bad+`"}`), nil, ownerAddress, false, maxGas, "")
	}

	// The owner is untouched by every one of them, and still works.
	CallContract(t, ct, "getOwner", []byte(""), nil, anyone, true, maxGas, `{"owner":"hive:tibfox"}`)
	CallContract(t, ct, "mint", []byte(`{"amount":"1"}`), nil, ownerAddress, true, maxGas, "")
}

// The addresses that CAN hold the contract: a Hive user, another contract, and
// an EVM user. Each is handed ownership and proven able to exercise it.
func TestHardening_ChangeOwnerAcceptsEverySignableDomain(t *testing.T) {
	const evmOwner = "did:pkh:eip155:1:0x5555763613a12d8f3e73be831dff8598089d3dca"

	for _, good := range []string{"hive:dao", evmOwner} {
		ct := stakingSetup(t)
		// sdk.VerifyAddress does real work for the non-Hive domains, and
		// changeOwner is where that shows: 138 RC for a hive: name, 864 RC for a
		// contract: id (a base58 checksum decode) and ~1103 RC for an EVM DID,
		// which is over the ordinary 100M gas ceiling. A one-off per handover.
		CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"`+good+`"}`), nil, ownerAddress, true, rewardGas, "")
		CallContract(t, ct, "getOwner", []byte(""), nil, anyone, true, maxGas, `{"owner":"`+good+`"}`)

		// Only a hive: account gets the 10,000 RC free tier, so an EVM owner
		// cannot act until it holds ledger HBD. Worth knowing before handing a
		// token to a non-Hive identity.
		fundRC(ct, good)

		// The new owner can actually act, and the old one cannot.
		CallContract(t, ct, "mint", []byte(`{"amount":"5"}`), nil, good, true, maxGas, "")
		CallContract(t, ct, "mint", []byte(`{"amount":"5"}`), nil, ownerAddress, false, maxGas, "")
	}

	// A contract: id is accepted and recorded, but THAT IT CAN THEN ACT IS NOT
	// ASSERTED HERE. A top-level contract: caller cannot be driven in this
	// harness: the RC payer is the caller, the free tier is hive:-only, and
	// ct.Deposit will not credit a contract: address -- it stays at 0 RC and
	// every call dies with "minimum RC requirement is not met" before the
	// contract runs. Closing that needs a second compiled contract registered
	// via ct.RegisterContract. Asserting only what the harness can actually
	// show, rather than weakening the assertion to make it pass.
	ct := stakingSetup(t)
	CallContract(t, ct, "changeOwner", []byte(`{"newOwner":"`+realContractAddr+`"}`),
		nil, ownerAddress, true, rewardGas, "")
	CallContract(t, ct, "getOwner", []byte(""), nil, anyone, true, maxGas, `{"owner":"`+realContractAddr+`"}`)
	CallContract(t, ct, "mint", []byte(`{"amount":"5"}`), nil, ownerAddress, false, maxGas, "")
}

// An absent amount is not a zero amount.
//
// All three allowance writers used to default a missing amount to 0. The
// dangerous direction is decreaseAllowance: a client that dropped or misnamed
// the field while REVOKING got {"success":true} and a fully intact allowance.
func TestHardening_AllowanceRequiresAnExplicitAmount(t *testing.T) {
	ct := stakingSetup(t)
	CallContract(t, ct, "approve", []byte(`{"spender":"`+bob+`","amount":"500"}`), nil, alice, true, maxGas, "")

	for _, action := range []string{"approve", "increaseAllowance", "decreaseAllowance"} {
		// Field absent, null, and misnamed.
		assertAbort(t, ct, action, `{"spender":"`+bob+`"}`, alice, "Amount required")
		assertAbort(t, ct, action, `{"spender":"`+bob+`","amount":null}`, alice, "Amount required")
		assertAbort(t, ct, action, `{"spender":"`+bob+`","value":"500"}`, alice, "Amount required")
	}

	// None of that touched the grant: a failed revoke must not read as a
	// successful one.
	CallContract(t, ct, "allowance", []byte(`{"owner":"`+alice+`","spender":"`+bob+`"}`), nil, anyone, true, maxGas,
		`{"allowance":"500"}`)

	// An EXPLICIT zero still works, and is still how a grant is revoked.
	CallContract(t, ct, "approve", []byte(`{"spender":"`+bob+`","amount":"0"}`), nil, alice, true, maxGas, "")
	CallContract(t, ct, "allowance", []byte(`{"owner":"`+alice+`","spender":"`+bob+`"}`), nil, anyone, true, maxGas,
		`{"allowance":"0"}`)
}

// decimals is immutable and has no setter, so a typo in the key name used to
// mint a permanent 0-decimal token: every amount off by 10^decimals against
// what wallets and the DEX router expect, with no way to correct it.
func TestHardening_InitRequiresExplicitDecimals(t *testing.T) {
	for _, bad := range []string{
		`{"name":"T","symbol":"T","maxSupply":"1000"}`,                 // absent
		`{"name":"T","symbol":"T","decimals":null,"maxSupply":"1000"}`, // null
		`{"name":"T","symbol":"T","decimal":3,"maxSupply":"1000"}`,     // misspelled
		`{"name":"T","symbol":"T","decimalss":3,"maxSupply":"1000"}`,   // misspelled
	} {
		ct := SetupContractTest()
		assertAbort(t, ct, "init", bad, ownerAddress, "Decimals required")
		// Nothing was written: the contract is still uninitialised.
		CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, false, maxGas, "")
	}

	// An EXPLICIT zero is a legitimate token, which is exactly why absence
	// needed its own flag rather than reusing the zero value.
	ct := SetupContractTest()
	CallContract(t, ct, "init", []byte(`{"name":"T","symbol":"T","decimals":0,"maxSupply":"1000"}`),
		nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "getInfo", []byte(""), nil, anyone, true, maxGas,
		`{"name":"T","symbol":"T","decimals":"0","maxSupply":"1000"}`)
}

// The allowance key is the contract's only two-field key, so it is the only one
// that can be split ambiguously: ("a|b","c") and ("a","b|c") name the same
// object. Payload addresses were already screened for '|', but the allowance
// OWNER is the caller, which was not -- so a caller carrying the delimiter could
// grant itself an allowance over a victim's balance and spend it.
//
// No caller the node currently produces contains '|', so this was latent, not
// live. It is pinned because the contract cites the invariant as a guarantee.
func TestHardening_AllowanceKeyCannotBeForgedByAPipedCaller(t *testing.T) {
	ct := stakingSetup(t)
	const (
		victim        = "did:evil"
		pipedCaller   = victim + "|" + bob
		forgedSpender = bob + "|" + carol
	)
	fundRC(ct, pipedCaller)
	fundRC(ct, forgedSpender)
	CallContract(t, ct, "transfer", []byte(`{"to":"`+victim+`","amount":"400"}`), nil, ownerAddress, true, maxGas, "")

	// The grant that used to land in the victim's namespace is refused.
	assertAbort(t, ct, "approve", `{"spender":"`+carol+`","amount":"500"}`, pipedCaller, "Invalid character in address")

	// So the forged spender has nothing to draw on, and the victim keeps its
	// balance.
	CallContract(t, ct, "allowance", []byte(`{"owner":"`+victim+`","spender":"`+forgedSpender+`"}`),
		nil, anyone, false, maxGas, "")
	CallContract(t, ct, "transferFrom",
		[]byte(`{"from":"`+victim+`","to":"`+anyone+`","amount":"400"}`), nil, forgedSpender, false, maxGas, "")
	balanceIs(t, ct, victim, "400")
}

// init must not silently reinterpret an explicit unstakeBlocks of 0.
//
// setUnstakePeriod reads blocks:0 as INSTANT unbonding; init used to read
// unstakeBlocks:0 as "use the 28800 default". One literal, two meanings, same
// contract -- and a deployer who meant "no lock" got a lock, while picking the
// other meaning would hand a deployer who meant "default" an instant exit with
// no lock at all. Refused rather than guessed.
func TestHardening_InitRefusesAnAmbiguousZeroUnstakePeriod(t *testing.T) {
	ct := SetupContractTest()
	assertAbort(t, ct, "init",
		`{"name":"T","symbol":"T","decimals":3,"maxSupply":"1000","unstakeBlocks":0}`,
		ownerAddress, "omit the field for the default")

	// Omitting it is how you ask for the default.
	CallContract(t, ct, "init", []byte(`{"name":"T","symbol":"T","decimals":3,"maxSupply":"1000"}`),
		nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"28800",`)

	// And setUnstakePeriod is how you ask for an instant exit -- still 0, still
	// accepted, still meaning instant.
	CallContract(t, ct, "setUnstakePeriod", []byte(`{"blocks":0}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stakingInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalStaked":"0","stakers":"0","unstakeBlocks":"0",`)
}
