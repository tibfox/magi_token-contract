package contract_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"vsc-node/lib/test_utils"
	"vsc-node/modules/common/params"
	stateEngine "vsc-node/modules/state-processing"

	"github.com/stretchr/testify/assert"
)

// ===================================
// Rewards for stakers (contract/reward.go)
// ===================================
//
// These run against the no-pause build, because set_reward and pay_reward are
// not in the default build at all (reward.go is `//go:build nopause`). Both
// extra artifacts are built by hand, like artifacts/main.wasm — see readme,
// "Test".
//
// The token's job here is narrow and worth pinning down exactly: it keeps the
// clock and the ceiling, and it lets ONE named contract print what that clock
// has come to. Everything about who staked what lives in the staking contract,
// which is another repo, so these tests use the smallest possible stand-in
// (stakingstub/) for the one thing that cannot be faked: a real
// contract-to-contract call.

//go:embed artifacts/token-nopause.wasm
var NoPauseWasm []byte

//go:embed artifacts/stakingstub.wasm
var StakingStubWasm []byte

// Two well-formed contract ids. sdk.VerifyAddress checks the shape, so these
// cannot be made-up words.
const stakingContractID = "vsc1BkWohDf5fPcwn7V9B9ar6TyiWc3A2ZGJ4t"
const otherContractID = "vsc1BkWohDf5fPcwn7V9B9ar6TyiWc3A2ZGJ5t"

// A schedule of 3,600,000 base units an hour is 1,000 a second, which keeps
// every expected figure in these tests a round number.
const perHour = "3600000"
const perSecond = 1000

// Two timestamps the node would really pass (state-processing/utils.go formats
// them as 2006-01-02T15:04:05Z; a Hive block's own are the same without the Z).
const atStart = "2025-09-03T00:00:00"

// atStartUnix is what blockTime() must make of atStart.
const atStartUnix = 1756857600

// secondsAfterStart is a timestamp n seconds after atStart, n < 60.
func secondsAfterStart(n int) string {
	return fmt.Sprintf("2025-09-03T00:00:%02d", n)
}

// SetupRewardTest registers the no-pause token and the stand-in staking
// contract, and funds the Hive accounts that sign.
func SetupRewardTest() *test_utils.ContractTest {
	CleanBadgerDB()
	ct := test_utils.NewContractTest()
	ct.IoWriteRcCost = params.WRITE_IO_GAS_RC_COST_V0_15
	ct.RcChargeCapped = true
	ct.RegisterContract(ContractID, ownerAddress, NoPauseWasm)
	ct.RegisterContract(stakingContractID, ownerAddress, StakingStubWasm)
	ct.Deposit(ownerAddress, 1_000_000, "hbd")
	ct.Deposit("hive:alice", 1_000_000, "hbd")
	ct.IncrementBlocks(2)
	return &ct
}

// CallAt is CallContract with a say over the block's time and no assertions of
// its own: a reward is a function of the clock, so most of these tests need
// several calls at times they choose.
func CallAt(ct *test_utils.ContractTest, action, payload, who, timestamp string) test_utils.ContractTestCallResult {
	r := ct.Call(stateEngine.TxVscCallContract{
		Caller: who,
		Self: stateEngine.TxSelf{
			TxId:          fmt.Sprintf("%s-%s-%s-tx", action, who, timestamp),
			BlockId:       "block1",
			Timestamp:     timestamp,
			RequiredAuths: []string{who},
		},
		ContractId: ContractID,
		Action:     action,
		Payload:    json.RawMessage(payload),
		RcLimit:    40_000,
	})
	fmt.Printf("%s %q by %s at %s -> ok=%v ret=%q %s\n", action, payload, who, timestamp, r.Success, r.Ret, r.ErrMsg)
	return r
}

// AskReward drives pay_reward the way the chain does: the staking contract
// calls it, inside one transaction a Hive account signed and pays the RC for.
func AskReward(ct *test_utils.ContractTest, to, amount, timestamp string) test_utils.ContractTestCallResult {
	r := ct.Call(stateEngine.TxVscCallContract{
		Caller: "hive:alice",
		Self: stateEngine.TxSelf{
			TxId:          fmt.Sprintf("ask-%s-%s-%s-tx", to, amount, timestamp),
			BlockId:       "block1",
			Timestamp:     timestamp,
			RequiredAuths: []string{"hive:alice"},
		},
		ContractId: stakingContractID,
		Action:     "ask",
		Payload:    json.RawMessage(ContractID + "|" + to + "|" + amount),
		RcLimit:    40_000,
	})
	fmt.Printf("ask %s %s at %s -> ok=%v ret=%q %s\n", to, amount, timestamp, r.Success, r.Ret, r.ErrMsg)
	return r
}

// rewardRow reads the schedule the token keeps for a staking contract:
// {amount}|{seconds}|{since}|{printed before}|{where it ends}|{paid}
func rewardRow(t *testing.T, ct *test_utils.ContractTest, contractID string) []string {
	t.Helper()
	row := ct.StateGet(ContractID, "rw|"+contractID)
	if row == "" {
		return nil
	}
	f := strings.Split(row, "|")
	assert.Len(t, f, 6, "a schedule has six fields: "+row)
	return f
}

// supplyOf answers totalSupply as a number.
func supplyOf(t *testing.T, ct *test_utils.ContractTest, timestamp string) int64 {
	t.Helper()
	r := CallAt(ct, "totalSupply", "", "hive:anyone", timestamp)
	assert.True(t, r.Success, "totalSupply")
	var out struct {
		TotalSupply string `json:"totalSupply"`
	}
	assert.NoError(t, json.Unmarshal([]byte(r.Ret), &out))
	n, err := strconv.ParseInt(out.TotalSupply, 10, 64)
	assert.NoError(t, err)
	return n
}

// --- set_reward ---

func TestSetRewardWritesTheSchedule(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)

	assert.True(t, CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart).Success)

	f := rewardRow(t, ct, stakingContractID)
	assert.Equal(t, perHour, f[0], "the amount is kept as it was given")
	assert.Equal(t, "3600", f[1], "one hour is kept as seconds")
	assert.Equal(t, strconv.Itoa(atStartUnix), f[2], "the clock starts at this block")
	assert.Equal(t, "0", f[3], "nothing was printed before")
	assert.Equal(t, "1000000000", f[4], "it ends at what the max supply leaves")
	assert.Equal(t, "0", f[5], "nothing is paid out yet")
}

// The whole schedule hangs off blockTime(), which parses the block's timestamp
// by hand. A leap day is where such a parser goes wrong.
func TestSetRewardReadsTheBlockTimeOnALeapDay(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, "2024-02-29T23:59:59")

	assert.True(t, CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, "2024-02-29T23:59:59").Success)

	assert.Equal(t, "1709251199", rewardRow(t, ct, stakingContractID)[2], "2024-02-29T23:59:59 UTC in unix seconds")
}

func TestSetRewardOnlyByTheOwner(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)

	assert.False(t, CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", "hive:alice", atStart).Success,
		"anybody else must not set a schedule")
	assert.Nil(t, rewardRow(t, ct, stakingContractID), "and must not leave one behind")
}

func TestSetRewardRefusesABadPayload(t *testing.T) {
	bad := map[string]string{
		"nothing at all":                 "",
		"no hours":                       stakingContractID + "|" + perHour,
		"a fourth field":                 stakingContractID + "|" + perHour + "|1|1",
		"not a contract":                 "tibfox|" + perHour + "|1",
		"a hive account":                 "hive:tibfox|" + perHour + "|1",
		"an amount that is words":        stakingContractID + "|lots|1",
		"an amount with a zero in front": stakingContractID + "|0" + perHour + "|1",
		"an amount over the max supply":  stakingContractID + "|1000000001|1",
		"no hours but an amount":         stakingContractID + "|" + perHour + "|0",
		"more hours than a month":        stakingContractID + "|" + perHour + "|721",
		"hours that are words":           stakingContractID + "|" + perHour + "|often",
		"hours below zero":               stakingContractID + "|" + perHour + "|-1",
	}
	for why, payload := range bad {
		t.Run(why, func(t *testing.T) {
			ct := SetupRewardTest()
			CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
			assert.False(t, CallAt(ct, "set_reward", payload, ownerAddress, atStart).Success, why)
			assert.Nil(t, rewardRow(t, ct, stakingContractID), "nothing was written")
		})
	}
}

func TestSetRewardTakesTheLongestAllowedInterval(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)

	assert.True(t, CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|720", ownerAddress, atStart).Success,
		"720 hours is the last one that counts")
	assert.Equal(t, strconv.Itoa(720*3600), rewardRow(t, ct, stakingContractID)[1])
}

// A new schedule must not wipe what the old one had come to: it is banked in
// the fourth field and goes on being payable.
func TestSetRewardBanksWhatWasEarnedSoFar(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	// Thirty seconds at 1,000 a second, then half the rate.
	assert.True(t, CallAt(ct, "set_reward", stakingContractID+"|1800000|1", ownerAddress, secondsAfterStart(30)).Success)

	f := rewardRow(t, ct, stakingContractID)
	assert.Equal(t, strconv.Itoa(30*perSecond), f[3], "thirty seconds of the old schedule are kept")
	assert.Equal(t, strconv.Itoa(atStartUnix+30), f[2], "the new one counts from now")
}

// Amount 0 with hours 0 is the one way out that never asks the staking
// contract, so a contract whose code went bad cannot hold the reward open.
func TestSetRewardEndsWithoutAskingTheStakingContract(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	assert.True(t, CallAt(ct, "set_reward", stakingContractID+"|0|0", ownerAddress, secondsAfterStart(30)).Success)

	f := rewardRow(t, ct, stakingContractID)
	assert.Equal(t, "0", f[0], "nothing is printed from here on")
	assert.Equal(t, strconv.Itoa(30*perSecond), f[3], "what was earned stays earned")
}

// --- pay_reward ---

func TestPayRewardOnlyFromAContract(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	assert.False(t, CallAt(ct, "pay_reward", "hive:alice|1000", "hive:alice", secondsAfterStart(10)).Success,
		"a hive account must not print tokens")
	assert.False(t, CallAt(ct, "pay_reward", "hive:alice|1000", ownerAddress, secondsAfterStart(10)).Success,
		"not even the owner")
	assert.Equal(t, int64(0), supplyOf(t, ct, secondsAfterStart(11)))
}

func TestPayRewardOnlyForAContractWithASchedule(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	// The schedule names another contract than the one that asks.
	CallAt(ct, "set_reward", otherContractID+"|"+perHour+"|1", ownerAddress, atStart)

	assert.False(t, AskReward(ct, "hive:bob", "1000", secondsAfterStart(10)).Success,
		"a contract without a schedule of its own gets nothing")
	assert.Equal(t, int64(0), supplyOf(t, ct, secondsAfterStart(11)))
}

// The point of keeping the clock in the token: however much the staking
// contract asks for, it can only have what the schedule has come to.
func TestPayRewardPaysOnlyWhatTheScheduleHasPrinted(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	r := AskReward(ct, "hive:bob", "1000000000", secondsAfterStart(10))
	assert.True(t, r.Success, "the named staking contract may print")
	assert.Equal(t, strconv.Itoa(10*perSecond), strings.Trim(r.Ret, `"`), "ten seconds, not the million it asked for")

	assert.Equal(t, int64(10*perSecond), supplyOf(t, ct, secondsAfterStart(11)), "and only that much was minted")
	assert.Equal(t, strconv.Itoa(10*perSecond), rewardRow(t, ct, stakingContractID)[5], "the row counts what it paid")
}

func TestPayRewardPaysLessThanAskedTwiceOver(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	// Ten seconds in, ask for less than has been printed: it gets what it asked.
	r := AskReward(ct, "hive:bob", "4000", secondsAfterStart(10))
	assert.Equal(t, "4000", strings.Trim(r.Ret, `"`), "a modest request is paid in full")

	// Ten seconds later, 20,000 has been printed and 4,000 of it is paid.
	r = AskReward(ct, "hive:bob", "1000000000", secondsAfterStart(20))
	assert.Equal(t, strconv.Itoa(20*perSecond-4000), strings.Trim(r.Ret, `"`), "the rest of what was printed, no more")
	assert.Equal(t, int64(20*perSecond), supplyOf(t, ct, secondsAfterStart(21)))
}

func TestPayRewardTwiceInTheSameSecondPaysNothingTwice(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	assert.Equal(t, strconv.Itoa(10*perSecond), strings.Trim(AskReward(ct, "hive:bob", "1000000000", secondsAfterStart(10)).Ret, `"`))
	r := AskReward(ct, "hive:bob", "1000000000", secondsAfterStart(10))
	assert.True(t, r.Success, "asking again is not an error")
	assert.Equal(t, "0", strings.Trim(r.Ret, `"`), "but there is nothing more to have")
	assert.Equal(t, int64(10*perSecond), supplyOf(t, ct, secondsAfterStart(11)), "nothing was minted twice")
}

func TestPayRewardRefusesABadPayload(t *testing.T) {
	for why, pair := range map[string][2]string{
		"no amount":               {"hive:bob", ""},
		"an amount in words":      {"hive:bob", "lots"},
		"an amount below nothing": {"hive:bob", "-1"},
		"no address":              {"", "1000"},
	} {
		t.Run(why, func(t *testing.T) {
			ct := SetupRewardTest()
			CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
			CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

			assert.False(t, AskReward(ct, pair[0], pair[1], secondsAfterStart(10)).Success, why)
			assert.Equal(t, int64(0), supplyOf(t, ct, secondsAfterStart(11)), "nothing was minted")
		})
	}
}

// What the owner mints for themselves comes out of the same max supply, so it
// takes the stakers' reward with it. The token still cannot print past the max
// supply — that is the part that matters — but the schedule goes on counting
// in the row while nothing can be paid out of it.
func TestPayRewardStopsAtTheMaxSupply(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)
	CallAt(ct, "mint", `{"to":"hive:tibfox","amount":"1000000000"}`, ownerAddress, secondsAfterStart(5))

	r := AskReward(ct, "hive:bob", "1000000000", secondsAfterStart(10))
	assert.True(t, r.Success, "asking is not an error")
	assert.Equal(t, "0", strings.Trim(r.Ret, `"`), "there is nothing left to print")
	assert.Equal(t, int64(1_000_000_000), supplyOf(t, ct, secondsAfterStart(11)), "the max supply holds")
	// The fourth field is only written when a schedule is set, so it still reads
	// 0 here; what the schedule has come to since then is worked out from the
	// clock on every call. Nothing of it can be collected while the supply is at
	// the max, and the owner's own mint is what took it.
	f := rewardRow(t, ct, stakingContractID)
	assert.Equal(t, "0", f[5], "nothing could be paid out of it")
}

// The token does not check that a recipient is a real account: validateAddress
// only refuses an over-long one and the "|" its own rows are split on. A reward
// can therefore be minted to a word that nobody can spend from — the same as
// transfer and mint have always allowed, so this is the token's convention and
// not something the reward brought in. If that is ever tightened, tighten it in
// one place and this test is where it shows.
func TestPayRewardDoesNotCheckTheRecipientIsARealAccount(t *testing.T) {
	ct := SetupRewardTest()
	CallAt(ct, "init", string(DefaultInitPayload), ownerAddress, atStart)
	CallAt(ct, "set_reward", stakingContractID+"|"+perHour+"|1", ownerAddress, atStart)

	r := AskReward(ct, "tibfox", "1000", secondsAfterStart(10))
	assert.True(t, r.Success, "a bare word is taken as an address")
	assert.Equal(t, "1000", strings.Trim(r.Ret, `"`))
	assert.Equal(t, int64(1000), supplyOf(t, ct, secondsAfterStart(11)), "and the tokens are minted to it")
}
