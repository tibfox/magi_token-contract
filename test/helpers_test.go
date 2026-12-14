package contract_test

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"vsc-node/lib/test_utils"
	"vsc-node/modules/common/params"
	contract_session "vsc-node/modules/contract/session"
	"vsc-node/modules/db/vsc/contracts"
	stateEngine "vsc-node/modules/state-processing"

	"github.com/stretchr/testify/assert"
)

var _ = embed.FS{} // just so "embed" can be imported

const ContractID = "vsctestcontract"
const ownerAddress = "hive:tibfox"

// TestMain ensures the libp2p test config binds to a random port. The
// upstream default is 10720, which collides with anything already listening
// (e.g. a Docker container forwarding the same port on the host). Writing
// data/config/p2pConfig.json before tests run causes test_utils.NewContractTest
// to load Port=0 and let the kernel pick a free port.
func TestMain(m *testing.M) {
	if err := os.MkdirAll("data/config", 0755); err != nil {
		panic(fmt.Sprintf("failed to create data/config: %v", err))
	}
	cfg := []byte(`{"Port":0,"ServerMode":false,"AllowPrivate":false,"Bootnodes":[],"AnnounceAddrs":[]}`)
	if err := os.WriteFile("data/config/p2pConfig.json", cfg, 0644); err != nil {
		panic(fmt.Sprintf("failed to write p2pConfig.json: %v", err))
	}
	os.Exit(m.Run())
}

// Default init payload for tests
var DefaultInitPayload = []byte(`{"name":"Magi Token","symbol":"MAGI","decimals":3,"maxSupply":"1000000000"}`)

//go:embed artifacts/main.wasm
var ContractWasm []byte

// Setup an Instance of a test
func SetupContractTest() *test_utils.ContractTest {
	CleanBadgerDB()
	ct := test_utils.NewContractTest()
	// Charge what the live chain charges. Mainnet is past consensus 0.15.0, so a
	// new stored byte costs 1 RC, not 19, and a call that runs out is charged at
	// most what it was given to spend. The harness defaults to the pre-0.15.0
	// price, which would measure RC the chain no longer asks for.
	ct.IoWriteRcCost = params.WRITE_IO_GAS_RC_COST_V0_15
	ct.RcChargeCapped = true
	ct.RegisterContract(ContractID, ownerAddress, ContractWasm)
	return &ct
}

// clean the db for multiple (sequential) tests
func CleanBadgerDB() {
	err := os.RemoveAll("data/badger")
	if err != nil {
		panic("failed to remove data/badger")
	}
}

// CallContract executes a contract action and asserts basic success
func CallContract(
	t *testing.T,
	ct *test_utils.ContractTest,
	action string,
	payload json.RawMessage,
	intents []contracts.Intent,
	authUser string,
	expectedResult bool,
	maxGas uint,
	expectedOutput string,

) test_utils.ContractTestCallResult {
	fmt.Println(action)
	fmt.Println(string(payload))
	result := ct.Call(stateEngine.TxVscCallContract{
		Caller: authUser,

		Self: stateEngine.TxSelf{
			TxId:                 fmt.Sprintf("%s-tx", action),
			BlockId:              "block1",
			Index:                0,
			OpIndex:              0,
			Timestamp:            "2025-09-03T00:00:00",
			RequiredAuths:        []string{authUser},
			RequiredPostingAuths: []string{},
		},
		ContractId: ContractID,
		Action:     action,
		Payload:    payload,
		RcLimit:    10000,
		Intents:    intents,
	})

	PrintLogs(result.Logs)
	PrintErrorIfFailed(result)
	fmt.Printf("return msg: %s\n", result.Ret)
	fmt.Printf("RC used: %d\n", result.RcUsed)
	fmt.Printf("gas used: %d\n", result.GasUsed)
	fmt.Printf("gas max : %d\n", maxGas)

	assert.LessOrEqual(t, result.GasUsed, maxGas, fmt.Sprintf("Gas %d exceeded limit %d", result.GasUsed, maxGas))

	if expectedResult {
		assert.True(t, result.Success, "Contract action failed with "+result.Ret)
	} else {
		assert.False(t, result.Success, "Contract action did not fail (as expected)")
	}
	if expectedOutput != "" {
		assert.True(t, startsWith(result.Ret, expectedOutput), true)
	}
	return result
}

// startsWith checks whether s begins with prefix, with no allocation.
func startsWith(s, prefix string) bool {
	if len(prefix) > len(s) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if s[i] != prefix[i] {
			return false
		}
	}
	return true
}

// PrintLogs prints all logs from a contract call
func PrintLogs(logs map[string]contract_session.LogOutput) {
	for key, values := range logs {
		for _, v := range values.Logs {
			fmt.Printf("[%s] %s\n", key, v)
		}
	}
}

// PrintErrorIfFailed prints error if the contract call failed
func PrintErrorIfFailed(result test_utils.ContractTestCallResult) {
	if !result.Success {
		fmt.Println(result.Err, result.ErrMsg)
	}
}

// ToJSONRaw converts Go objects to json.RawMessage
func ToJSONRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("failed to marshal JSON: %v", err))
	}
	return b
}

// PayloadToJSON safely converts payloads to json.RawMessage
func PayloadToJSON(v any) json.RawMessage {
	switch val := v.(type) {
	case string:
		return json.RawMessage([]byte(val)) // no quoting
	case json.RawMessage:
		return val
	default:
		return ToJSONRaw(val) // fallback to normal marshaling
	}
}

type ContractTestCase struct {
	Name          string
	Action        string
	Payload       any
	Intents       []contracts.Intent
	ExpectLogs    bool
	AuthUser      string
	ExpectSuccess bool
}

// for table-driven tests
func RunContractTests(t *testing.T, ct *test_utils.ContractTest, tests []ContractTestCase) {
	for _, tt := range tests {
		tt := tt // capture range variable
		t.Run(tt.Name, func(t *testing.T) {
			CallContract(t, ct, tt.Action, PayloadToJSON(tt.Payload), tt.Intents, tt.AuthUser, tt.ExpectSuccess, uint(100_000_000), "")
		})
	}
}

func toStringPtr(s string) *string {
	return &s
}
