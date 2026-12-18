package contract_test

import "testing"

// ===================================
// Mint Policy Tests (burnIsFinal)
// ===================================
//
// maxSupply caps one of two different things, fixed at init:
//   - default:           the CIRCULATING supply, so a burn frees the amount to
//                        be minted again
//   - burnIsFinal: true  the CUMULATIVE amount ever minted, so a burn gives up
//                        the right to mint that amount for good

const capPayload = `{"name":"Magi Token","symbol":"MAGI","decimals":3,"maxSupply":"1000"`

// The default: burned tokens return to the mintable pool.
func TestMintPolicy_DefaultBurnFreesMintableSupply(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init", []byte(capPayload+`}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"0","maxSupply":"1000","mintable":"1000","burnIsFinal":false}`)

	CallContract(t, ct, "mint", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"1000","minted":"1000","maxSupply":"1000","mintable":"0","burnIsFinal":false}`)

	CallContract(t, ct, "burn", []byte(`{"amount":"400"}`), nil, ownerAddress, true, maxGas, "")
	// The burn gave the 400 back: mintable again, and cumulative minted stays
	// at 1000 as a record of what was issued.
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"600","minted":"1000","maxSupply":"1000","mintable":"400","burnIsFinal":false}`)

	CallContract(t, ct, "mint", []byte(`{"amount":"401"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"400"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"1000","minted":"1400","maxSupply":"1000","mintable":"0","burnIsFinal":false}`)
	CallContract(t, ct, "mint", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")
}

// With the flag on, the same sequence cannot re-mint.
func TestMintPolicy_FinalBurnDoesNotFreeMintableSupply(t *testing.T) {
	ct := SetupContractTest()
	res := CallContract(t, ct, "init", []byte(capPayload+`,"burnIsFinal":true}`), nil, ownerAddress, true, maxGas, "")
	assertLogged(t, res, `{"type":"burnPolicy","attributes":{"by":"hive:tibfox","burnIsFinal":"true"}}`)
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"0","maxSupply":"1000","mintable":"1000","burnIsFinal":true}`)

	CallContract(t, ct, "mint", []byte(`{"amount":"600"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"400"}`), nil, ownerAddress, true, maxGas, "")

	// Circulating dropped to 200, but 600 were minted, so only 400 are left.
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"200","minted":"600","maxSupply":"1000","mintable":"400","burnIsFinal":true}`)
	CallContract(t, ct, "mint", []byte(`{"amount":"401"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"400"}`), nil, ownerAddress, true, maxGas, "")

	// The cap is spent for good: burning everything does not reopen it.
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"600","minted":"1000","maxSupply":"1000","mintable":"0","burnIsFinal":true}`)
	CallContract(t, ct, "burn", []byte(`{"amount":"600"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"1000","maxSupply":"1000","mintable":"0","burnIsFinal":true}`)
	CallContract(t, ct, "mint", []byte(`{"amount":"1"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "totalSupply", []byte(""), nil, anyone, true, maxGas, `{"totalSupply":"0"}`)
}

// The flag is deploy-time only: there is no action that turns it on or off.
func TestMintPolicy_FlagIsImmutable(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init", []byte(capPayload+`,"burnIsFinal":true}`), nil, ownerAddress, true, maxGas, "")
	for _, action := range []string{"setBurnPolicy", "setBurnIsFinal", "burnPolicy", "setMintPolicy"} {
		CallContract(t, ct, action, []byte(`{"burnIsFinal":false}`), nil, ownerAddress, false, maxGas, "")
	}
	// A second init cannot relax it either.
	CallContract(t, ct, "init", []byte(capPayload+`}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"0","maxSupply":"1000","mintable":"1000","burnIsFinal":true}`)
}

// Only a real JSON bool switches it; a non-bool fails the whole init.
func TestMintPolicy_FlagParsing(t *testing.T) {
	// Explicit false is the default.
	ct := SetupContractTest()
	res := CallContract(t, ct, "init", []byte(capPayload+`,"burnIsFinal":false}`), nil, ownerAddress, true, maxGas, "")
	for _, line := range logLines(res) {
		assert_NotBurnPolicy(t, line)
	}
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"0","minted":"0","maxSupply":"1000","mintable":"1000","burnIsFinal":false}`)

	// A string is not a bool: the payload is rejected rather than read as false.
	ct2 := SetupContractTest()
	CallContract(t, ct2, "init", []byte(capPayload+`,"burnIsFinal":"true"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct2, "supplyInfo", []byte(""), nil, anyone, false, maxGas, "")
}

func assert_NotBurnPolicy(t *testing.T, line string) {
	t.Helper()
	if len(line) > 16 && line[:16] == `{"type":"burnPol` {
		t.Errorf("default init emitted a burn policy event: %s", line)
	}
}

// Staked tokens still cannot be burned under either policy.
func TestMintPolicy_FinalBurnStillRespectsStakeLock(t *testing.T) {
	ct := SetupContractTest()
	CallContract(t, ct, "init", []byte(capPayload+`,"burnIsFinal":true}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "mint", []byte(`{"amount":"1000"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "stake", []byte(`{"amount":"900"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"101"}`), nil, ownerAddress, false, maxGas, "")
	CallContract(t, ct, "burn", []byte(`{"amount":"100"}`), nil, ownerAddress, true, maxGas, "")
	CallContract(t, ct, "supplyInfo", []byte(""), nil, anyone, true, maxGas,
		`{"totalSupply":"900","minted":"1000","maxSupply":"1000","mintable":"0","burnIsFinal":true}`)
}
