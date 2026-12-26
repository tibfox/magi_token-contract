# MAGI Token

ERC-20 compliant token contract for the Magi Network.

## Overview

MAGI Token is a fungible token implementation with standard ERC-20 functionality plus additional features for pausability, ownership management, and safe allowance operations.

## Token Configuration

Token properties are configured at initialization via the `init` payload:

| Property   | Type   | Description                                          |
|------------|--------|------------------------------------------------------|
| name       | string | Token name (e.g., "Magi Token") — max 64 characters  |
| symbol     | string | Token symbol (e.g., "MAGI") — max 16 characters      |
| decimals   | uint8  | Decimal places (e.g., 3)                             |
| maxSupply  | string | Maximum mintable supply (big integer as string)      |

Example init payload:
```json
{"name": "Magi Token", "symbol": "MAGI", "decimals": 3, "maxSupply": "1000000000"}
```

## Amount Encoding

All amount fields (balances, supply, allowances) are encoded as **decimal strings** in JSON to support arbitrary precision and avoid floating-point precision loss. Internally, the contract uses Go's `math/big.Int` for arithmetic.

## Features

- **ERC-20 Compliant**: Standard token interface (`transfer`, `transferFrom`, `approve`, `allowance`, `balanceOf`, `totalSupply`)
- **Mintable**: Owner can mint new tokens up to max supply
- **Burnable**: Any holder can burn their own tokens
- **Pausable**: Owner can pause/unpause transfers
- **Ownership Transfer**: Owner can transfer contract ownership
- **Safe Allowance**: `increaseAllowance`/`decreaseAllowance` to prevent race conditions

## Functions

### Actions (State-Changing)

| Function            | Payload                                      | Access    |
|---------------------|----------------------------------------------|-----------|
| `init`              | `{"name": string, "symbol": string, "decimals": uint8, "maxSupply": string}` | ContractOwner |
| `mint`              | `{"amount": string}`                         | Owner     |
| `burn`              | `{"amount": string}`                         | Any       |
| `transfer`          | `{"to": string, "amount": string}`           | Any       |
| `transferFrom`      | `{"from": string, "to": string, "amount": string}` | Any |
| `approve`           | `{"spender": string, "amount": string}`      | Any       |
| `increaseAllowance` | `{"spender": string, "amount": string}`      | Any       |
| `decreaseAllowance` | `{"spender": string, "amount": string}`      | Any       |
| `pause`             | -                                            | Owner     |
| `unpause`           | -                                            | Owner     |
| `changeOwner`       | `{"newOwner": string}`                       | Owner     |

### Queries (Read-Only)

| Function      | Payload                                | Response                     |
|---------------|----------------------------------------|------------------------------|
| `balanceOf`   | `{"account": string}`                  | `{"balance": string}`        |
| `totalSupply` | -                                      | `{"totalSupply": string}`    |
| `allowance`   | `{"owner": string, "spender": string}` | `{"allowance": string}`      |
| `getOwner`    | -                                      | `{"owner": string}`          |
| `getInfo`     | -                                      | `{"name": string, "symbol": string, "decimals": string, "maxSupply": string}` |
| `isPaused`    | -                                      | `{"paused": bool}`           |

## Events

All events include `type` and `attributes`.

| Event Type         | Attributes                                    |
|--------------------|-----------------------------------------------|
| `init_magi_token`  | `owner`, `name`, `symbol`, `decimals`, `maxSupply` |
| `transfer`         | `from`, `to`, `amount`                        |
| `approval`         | `owner`, `spender`, `amount`                  |
| `ownerChange`      | `previousOwner`, `newOwner`                   |
| `paused`           | `by`                                          |
| `unpaused`         | `by`                                          |

### ERC-20 Event Compliance

- **Mint**: Emits `transfer` with `from: ""`
- **Burn**: Emits `transfer` with `to: ""`
- **transferFrom**: Emits both `transfer` and `approval` (for updated allowance)

## Input Validation & Security

The contract enforces the following limits on all user-controlled inputs:

| Field     | Constraint                            |
|-----------|---------------------------------------|
| `name`    | Max 64 characters                     |
| `symbol`  | Max 16 characters                     |
| `account` | Max 256 characters, no `\|` character |

The `\|` character is rejected in addresses because it is used as a delimiter in internal state keys (e.g., `bal|account`, `alw|owner|spender`). Pipe injection could cause state key collisions.

Numeric values (balances, supply, allowances) are stored as raw bytes using Go's `math/big.Int` serialization, eliminating any string parse vulnerabilities.

## Allowance Pattern (DEX Integration)

The allowance mechanism allows a third party (like a DEX) to transfer tokens on behalf of a user. This is essential for decentralized exchanges and other DeFi protocols.

### How It Works

```
1. User approves DEX to spend their tokens
2. DEX can transfer tokens from user to any recipient (up to approved amount)
3. Each transfer reduces the allowance
```

### DEX Integration Steps

**Step 1: User Approves DEX**

The user must first approve the DEX contract to spend their tokens:

```json
// User calls approve
{
  "action": "approve",
  "payload": {"spender": "hive:dex_contract", "amount": "5000000"}
}
```

**Step 2: DEX Executes Transfer**

When a trade occurs, the DEX transfers tokens from the user:

```json
// DEX contract calls transferFrom
{
  "action": "transferFrom",
  "payload": {"from": "hive:user", "to": "hive:buyer", "amount": "1000000"}
}
```

**Step 3: Allowance Auto-Decrements**

After the transfer, the allowance is automatically reduced:
- Original allowance: 5,000,000
- Transfer amount: 1,000,000
- Remaining allowance: 4,000,000

### Safe Allowance Management

To prevent race conditions (front-running attacks), use `increaseAllowance` and `decreaseAllowance` instead of setting absolute values with `approve`:

```json
// Increase existing allowance by 1000
{"action": "increaseAllowance", "payload": {"spender": "hive:dex", "amount": "1000"}}

// Decrease existing allowance by 500
{"action": "decreaseAllowance", "payload": {"spender": "hive:dex", "amount": "500"}}

// Revoke all allowance (set to 0)
{"action": "approve", "payload": {"spender": "hive:dex", "amount": "0"}}
```

### Example: Complete DEX Swap Flow

```
1. Alice has 10,000 MAGI tokens
2. Alice approves DEX for 5,000 tokens
3. Bob wants to buy 2,000 MAGI from Alice
4. DEX calls transferFrom(alice, bob, 2000)
5. Result:
   - Alice: 8,000 MAGI
   - Bob: 2,000 MAGI
   - Alice's DEX allowance: 3,000
6. DEX can still transfer up to 3,000 more from Alice
```

### Important Notes for DEX Developers

- Always check `allowance` before attempting `transferFrom`
- `transferFrom` will fail if allowance < amount
- `transferFrom` will fail if owner's balance < amount
- Both `transfer` and `approval` events are emitted on `transferFrom`
- Allowance management (`approve`, `increaseAllowance`, `decreaseAllowance`) works even when contract is paused
- Actual transfers (`transfer`, `transferFrom`) are blocked when paused

## SDK

`sdk/` is vendored **verbatim** from
[vsc-eco/go-contract-template](https://github.com/vsc-eco/go-contract-template)
and is byte-identical to the copy in every other Magi contract repo. Do not
edit it here — change it in the template and re-sync:

```bash
/path/to/go-contract-template/scripts/sync-sdk.sh .
```

The SDK exposes the host functions the node publishes in
`modules/wasm/sdk/sdk.go`. Which of them this repo's tests can actually execute
is set by the `replace vsc-node` pin in `go.mod`; a wrapper whose host function
is absent from that node makes the module fail to instantiate, so bump the pin
before calling a newer one.

## Build

```bash
GOTOOLCHAIN=go1.25.10 tinygo build -gc=custom -scheduler=none -panic=trap -no-debug -target=wasm-unknown -o test/artifacts/main.wasm ./contract
```

TinyGo 0.39 refuses a Go toolchain of 1.26 or newer, so the build needs one
between that and the 1.25.7 the node dependency asks for.

The `go` directive stays at **1.25.0** on purpose, so every contract is built
with exactly go1.25.0 and the deployed bytecode can be reproduced from the commit
alone. The directive does not reach the bytecode either way — building with it
raised to 1.25.7 produces a byte-identical module — so there is no reason to
raise it.

## Three builds

One source, three builds:

| Build | Tags | For |
|---|---|---|
| default | none | a token whose owner can pause it |
| no pause | `nopause` | a token its owner can list on the router. `pause`, `unpause` and `isPaused` do not exist |
| migration | `nopause migration` | a token that moves over from Hive Engine |

A router and a node recognise a build by its hash, so build with the same tools: tinygo 0.39.0, go 1.25.10, `GOWORK=off`.

```sh
F="-gc=custom -scheduler=none -panic=trap -no-debug -target=wasm-unknown"
GOWORK=off tinygo build $F -o main.wasm ./contract
GOWORK=off tinygo build $F -tags nopause -o token-nopause.wasm ./contract
GOWORK=off tinygo build $F -tags "nopause migration" -ldflags "-X main.listContract=vsc1..." -o token-migration.wasm ./contract
```

The migration build carries the address of the Hive Engine list contract. Without it `init_migration` refuses.

### The migration build

It has no `init`. The name, symbol, decimals and supply come from the list contract, not from the caller.

1. `init_migration` `{name}|{root}`: the owner, active key. Claims the name. The root is the head of the hash chain over the holder list.
2. `migrate_mint` `{next hash}|{account}:{amount},...`: anyone, any key, but not through another contract. It takes only the next batch of that list. A call that runs out of RC changes nothing and can be sent again.
3. `finalize`: the owner, active key, after the last batch. The token is live.

`cancel_migration` ends an unfinished migration for good and frees the name.

Until `finalize` no transfer, mint, burn or change of owner works, and the router does not list the token. After it, it is the no-pause token.

The migration is tested together with the list contract and the router in the he-migration repo.

### Rewards for stakers

Both builds without a pause have two more calls (`contract/reward.go`). They print new tokens for the stakers of a staking contract (he-migration, `stake`) on a schedule the owner sets.

- `set_reward` `{staking contract id}|{amount}|{hours}`: the owner, active key. That many base units every 1 to 720 hours, all stakers together. 0 ends it; what was printed until then stays theirs. It ends by itself at what the max supply left when it was set; after a burn, set it again to go on. The staking contract takes the change over in the same call. If its code went bad and refuses, `{staking contract id}|0|0` ends the reward without asking it. Only for that: a sound contract would go on sharing out by its copy until somebody calls `sync_reward`, and then the first to collect takes what others had earned.
- `pay_reward` `{address}|{amount}`: only a contract `set_reward` named. Pays at most what the schedule has come to and what the max supply leaves, and answers how much it paid.

State: `rw|{staking contract id}` = `{amount}|{seconds}|{since}|{before}|{end}|{paid}`. Tested with the staking contract in the he-migration repo.

## Test

```bash
GOTOOLCHAIN=go1.25.10 go test ./test/...
```

The suite needs three artifacts under `test/artifacts/`, none of them committed —
build them first:

```sh
F="-gc=custom -scheduler=none -panic=trap -no-debug -target=wasm-unknown"
GOWORK=off GOTOOLCHAIN=go1.25.10 tinygo build $F -o test/artifacts/main.wasm ./contract
GOWORK=off GOTOOLCHAIN=go1.25.10 tinygo build $F -tags nopause -o test/artifacts/token-nopause.wasm ./contract
GOWORK=off GOTOOLCHAIN=go1.25.10 tinygo build $F -o test/artifacts/stakingstub.wasm ./stakingstub
```

`token-nopause.wasm` and `stakingstub.wasm` are for the reward tests only
(`test/reward_test.go`). `set_reward` and `pay_reward` are not in the default
build at all, and `pay_reward` can only be reached from another contract, so
those tests need the no-pause build and the stand-in staking contract in
`stakingstub/`.

On a host whose default Go is 1.27 the WasmEdge cgo binding dies with
`invalid pointer found on stack` before any test runs, which is why the toolchain
is pinned here too.

`go test` will refuse to start with `updates to go.mod needed`, because the node
dependency requires a `go` directive of 1.25.7 and this repo declares 1.25.0.
Raise it locally and **do not commit that change**:

```bash
go mod edit -go=1.25.7 && GOTOOLCHAIN=go1.25.10 go test ./test/... ; go mod edit -go=1.25.0
```

## Project Structure

```
magi_token/
├── contract/
│   ├── main.go            # Entry point and state helpers
│   ├── token.go           # Exported WASM functions
│   ├── internal.go        # Internal helper functions
│   ├── types.go           # Type definitions
│   ├── types_tinyjson.go  # JSON serialization (tinyjson)
│   ├── reward.go          # Rewards for stakers (builds without a pause)
│   └── events.go          # Event emission
├── stakingstub/           # Stand-in staking contract, for the reward tests
├── sdk/                   # VSC SDK bindings
├── test/
│   ├── basic_test.go      # Core token tests (init, mint, transfer, burn)
│   ├── allowance_test.go  # Allowance tests (approve, transferFrom)
│   ├── pausable_test.go   # Pause/unpause tests
│   ├── bigint_test.go     # Big integer arithmetic & overflow tests
│   ├── edge_cases_test.go # Edge cases & negative tests
│   ├── lifecycle_test.go  # Comprehensive lifecycle test
│   ├── reward_test.go     # Rewards for stakers (set_reward, pay_reward)
│   ├── helpers_test.go    # Test utilities
│   └── artifacts/         # Compiled WASM
└── readme.md
```

## RC Consumption

Measured on the node this repo pins (see the `replace vsc-node` line in `go.mod`),
charging what mainnet charges today: from consensus **0.15.0** a new stored byte
costs **1 RC instead of 19**, and a call that runs out of budget is charged at most
what it was given to spend. Each figure is the median of that action's successful
calls over a verbose `go test ./test/...` run; the range is what different payload
sizes cost.

The `At 19 RC` column is the same suite re-run at the old price, so the two
columns differ only by the price.

| Function           | Avg RC | Range   | At 19 RC |
|--------------------|--------|---------|----------|
| Queries            | 100    | —       | 100      |
| pause / unpause    | 100    | —       | 106      |
| approve            | 134    | 123–170 | 170      |
| changeOwner        | 145    | 137–147 | 163      |
| burn               | 156    | 143–254 | 156      |
| decreaseAllowance  | 166    | 151–210 | 166      |
| increaseAllowance  | 166    | 158–210 | 166      |
| transfer           | 174    | 160–254 | 210      |
| mint               | 177    | 174–265 | 231      |
| init               | 245    | 245–339 | 821      |
| transferFrom       | 335    | 304–459 | 374      |

`init` fell 3.3× because its stored config is all new bytes. `burn`,
`increaseAllowance` and `decreaseAllowance` do not move at all: they rewrite a
value that already exists, and rewritten bytes were always charged the read
price. `pause` fell below the 100 RC minimum every call pays.

Three of the figures this replaces were measured over fewer test cases than the
suite now has, so they are not all a like-for-like comparison: the table
previously published 146 for `burn` (156 here at the same price), 183 for
`changeOwner` (163) and 373 for `transferFrom` (374).

Every action here is small enough that the 15,000 RC a slot's user contract
calls share from consensus 0.20.0 is not a practical limit — it takes about 40
`transferFrom` calls in one block to reach it.
