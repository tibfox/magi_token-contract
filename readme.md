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
| unstakeBlocks | uint64 | Optional. Blocks an unstake takes (default 28800, ~24h) |
| rewardBps | uint64 | Optional. Starting staking yield, in basis points per reward period (default 0 = no accrual) |
| rewardPeriodBlocks | uint64 | Optional. What `rewardBps` is measured over (default 201600, ~1 week). **Immutable** |
| burnIsFinal | bool | Optional, **immutable**. `false` (default) caps circulating supply, so burned tokens can be minted again; `true` caps the cumulative amount ever minted |

Example init payload:
```json
{"name": "Magi Token", "symbol": "MAGI", "decimals": 3, "maxSupply": "1000000000", "unstakeBlocks": 28800, "burnIsFinal": false, "rewardBps": 1000, "rewardPeriodBlocks": 201600}
```

## Amount Encoding

All amount fields (balances, supply, allowances) are encoded as **decimal strings** in JSON to support arbitrary precision and avoid floating-point precision loss. Internally, the contract uses Go's `math/big.Int` for arithmetic.

## Features

- **ERC-20 Compliant**: Standard token interface (`transfer`, `transferFrom`, `approve`, `allowance`, `balanceOf`, `totalSupply`)
- **Mintable**: Owner can mint new tokens up to max supply
- **Burnable**: Any holder can burn their own tokens
- **Final burns (optional)**: A deployment can decide at init whether burning frees the amount to be minted again, or gives up that right for good
- **Pausable**: Owner can pause/unpause transfers
- **Ownership Transfer**: Owner can transfer contract ownership
- **Safe Allowance**: `increaseAllowance`/`decreaseAllowance` to prevent race conditions
- **Staking**: Holders lock their own balance; unstaking takes a configurable number of blocks. Staked tokens cannot be transferred or burned
- **Staking Rewards**: Rewards accrue **per block**, at a rate the owner sets. The owner pushes them out; stakers never claim. Also an explicit receiver/amount list for one-off payments. Both are paid from a **reward pool** the owner funds, so the runway is public

## Functions

### Actions (State-Changing)

| Function            | Payload                                      | Access    |
|---------------------|----------------------------------------------|-----------|
| `init`              | `{"name": string, "symbol": string, "decimals": uint8, "maxSupply": string, "unstakeBlocks": uint64, "burnIsFinal": bool, "rewardBps": uint64, "rewardPeriodBlocks": uint64}` | ContractOwner |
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
| `stake`             | `{"amount": string}`                         | Any       |
| `unstake`           | `{"amount": string}`                         | Any       |
| `claimUnstake`      | -                                            | Any       |
| `setUnstakePeriod`  | `{"blocks": uint64}`                         | Owner     |
| `distributeRewards` | `{"start": uint64, "count": uint64}`         | Owner     |
| `setRewardRate`     | `{"bps": uint64}`                            | Owner     |
| `fundRewards`       | `{"amount": string}`                         | Owner     |
| `defundRewards`     | `{"amount": string}`                         | Owner     |
| `payRewards`        | `{"payouts": [{"to": string, "amount": string}]}` | Owner |

### Queries (Read-Only)

| Function      | Payload                                | Response                     |
|---------------|----------------------------------------|------------------------------|
| `balanceOf`   | `{"account": string}`                  | `{"balance": string}`        |
| `totalSupply` | -                                      | `{"totalSupply": string}`    |
| `allowance`   | `{"owner": string, "spender": string}` | `{"allowance": string}`      |
| `getOwner`    | -                                      | `{"owner": string}`          |
| `getInfo`     | -                                      | `{"name": string, "symbol": string, "decimals": string, "maxSupply": string}` |
| `isPaused`    | -                                      | `{"paused": bool}`           |
| `supplyInfo`  | -                                      | `{"totalSupply": string, "minted": string, "maxSupply": string, "mintable": string, "burnIsFinal": bool}` |
| `stakeOf`     | `{"account": string}`                  | `{"staked": string, "pending": string, "claimable": string, "locked": string, "available": string, "balance": string}` |
| `pendingUnstakes` | `{"account": string}`              | `{"entries": [{"amount": string, "releaseBlock": string, "claimable": bool}], "total": string, "claimable": string, "blockHeight": string}` |
| `totalStaked` | -                                      | `{"totalStaked": string}`    |
| `stakingInfo` | -                                      | `{"totalStaked": string, "stakers": string, "unstakeBlocks": string, "blockHeight": string, "rateBps": string, "rewardPeriodBlocks": string, "rewardPool": string}` |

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
| `staked`           | `account`, `amount`, `staked`, `totalStaked`  |
| `unstakeRequested` | `account`, `amount`, `releaseBlock`, `unstakeBlocks`, `staked`, `totalStaked` |
| `unstakeClaimed`   | `account`, `amount`, `pending`                |
| `unstakePeriodChanged` | `by`, `previousBlocks`, `blocks`          |
| `burnPolicy`       | `by`, `burnIsFinal` (init only, and only when opted in) |
| `rewardsDistributed` | `by`, `start`, `paid`, `skipped`, `total` |
| `rewardRateChanged` | `by`, `previousBps`, `bps`, `periodBlocks`    |
| `rewardsPaid`      | `by`, `paid`, `total`                         |
| `rewardsFunded`    | `by`, `amount`, `pool`                        |
| `rewardsDefunded`  | `by`, `amount`, `pool`                        |

Every attribute value is a string, including numbers and block heights.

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

`alw|owner|spender` is the only **two-field** key, so it is the only one that can
be split ambiguously: `("a|b","c")` and `("a","b|c")` name the same object. The
screen above covers addresses that arrive in a *payload*, but the allowance owner
is the **caller**, which never passes through it, so the check is applied inside
`allowanceKey` itself — at the one place the key is built — rather than assumed.
No caller the node currently produces contains `|`, so this was latent, but the
invariant is relied upon elsewhere.

### An absent field is not a zero field

Three entrypoints took a value whose zero is meaningful and could not tell it
from "not supplied". All three now require the field, and an explicit `0` still
does what it always did:

| Entrypoint | Field | What absence used to do |
|---|---|---|
| `setRewardRate` | `bps` | silently switched accrual **off** and returned success; not retroactive, so the lost periods could never be paid back |
| `approve` / `increaseAllowance` / `decreaseAllowance` | `amount` | a revoke that dropped or misnamed the field returned success with the allowance **fully intact**; `approve` silently wiped a grant |
| `init` | `decimals` | created a permanent **0-decimal** token — immutable, no setter, every amount off by 10^decimals |

`init` additionally **refuses an explicit `unstakeBlocks: 0`**. That literal meant
two different things in one contract: `setUnstakePeriod` reads `blocks: 0` as
*instant* unbonding, while `init` read it as *use the 28,800 default*. Guessing
either way silently hands some deployer the opposite of what they asked for, and
an instant exit is a security property to lose by accident. Omit the field for
the default; call `setUnstakePeriod` after init for an instant exit.

The field name is easy to get wrong for the rate in particular: `init` takes
`rewardBps`, `stakingInfo` reports `rateBps`, and `setRewardRate` takes `bps`.

### The owner must be an address the chain can authenticate

`changeOwner` validates `newOwner` with **`sdk.VerifyAddress`**, the host's own
classifier, and accepts only `user:hive`, `user:evm`, `user:btc`, `user:dash` or
`contract`. The reserved reward-pool address is refused outright.

This matters because the node prefixes every `required_auths` entry with `hive:`
before `msg.caller` is read, so a bare name can **never** be a caller. A
forgotten prefix — `changeOwner {"newOwner":"tibfox"}` — used to be accepted and
handed the contract to an identity that cannot sign: `mint`, `pause`, `unpause`
and every reward control then abort for everybody, permanently. Because
`changeOwner` is permitted while paused, pausing first froze every holder's
balance with it.

`VerifyAddress` is far stricter than anything worth reimplementing: it checks the
Hive name pattern and its 3–16 length, base58-checksums a `contract:` id and its
version byte, and is network-aware for EVM/BTC/Dash DIDs.

**Deployment note.** Using it adds `system.verify_address` to the wasm import
table. A node that does not publish that import fails to instantiate the module
— *every* entrypoint, not just `changeOwner`. It has been in the host since
2026-03-11 (BTC support 2026-04-15), well before this repo's `replace vsc-node`
pin and the 0.19 mainnet line, so any current node is fine; an older one is not.

It is applied to the **owner only**, deliberately. `reward_pool` classifies as
`unknown`, so screening ordinary transfer recipients with it would break the
documented pool-donation path (`transfer` to `reward_pool`).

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
- `transferFrom` will fail if the owner's **unlocked** balance < amount: `balanceOf` includes staked and unbonding tokens, `stakeOf.available` is what can actually move
- Both `transfer` and `approval` events are emitted on `transferFrom`
- Allowance management (`approve`, `increaseAllowance`, `decreaseAllowance`) works even when contract is paused
- Actual transfers (`transfer`, `transferFrom`) are blocked when paused

## Mint Policy: what `maxSupply` caps

`maxSupply` caps one of two different things, chosen at init and **fixed for the
life of the contract**:

| `burnIsFinal` | `maxSupply` caps | Burning... |
|---------------|------------------|------------|
| `false` (default) | the **circulating** supply (`totalSupply`) | frees the amount to be minted again |
| `true` | the **cumulative** amount ever minted (`minted`) | permanently gives up the right to mint that amount |

```
burnIsFinal: false              burnIsFinal: true
mint 1000  -> supply 1000       mint 1000  -> supply 1000, minted 1000
mint 1     -> REJECTED          mint 1     -> REJECTED
burn 400   -> supply 600        burn 400   -> supply 600, minted 1000
mint 400   -> ACCEPTED          mint 400   -> REJECTED (mintable is 0)
```

`minted` is maintained under both policies, so the cumulative figure is always
honest; it is only what the cap is *measured against* that differs. Read both
numbers, and the mintable remainder, with `supplyInfo`:

```json
{"totalSupply":"600","minted":"1000","maxSupply":"1000","mintable":"400","burnIsFinal":false}
```

`mintable` is the number a wallet actually wants ("x of y still available"):
once anything has been burned, `maxSupply - totalSupply` is the wrong answer
under the final-burn policy.

There is deliberately **no action that changes the flag**: a cap the owner can
lift later is not a cap. Two consequences:

- A deployment that wants final burns must say so in its `init` payload. It
  cannot be added afterwards.
- **Existing deployments cannot opt in**, including the live Fernlet and okinoko
  tokens: `init` has already run for them. Enabling it later would need a
  one-time, irreversible `enableFinalBurn` action that seeds `minted` from the
  current supply — and that seed can never reconstruct what was already minted
  and burned, so such an upgrade would forgive every burn made before it. That
  is a product decision, not a bug fix; it is not implemented here.

## Staking

Staking **locks a balance in place**; it does not move tokens to an escrow
account. `balanceOf` and `totalSupply` keep reporting everything an account
holds, and what staking changes is how much of that balance may leave:

```
locked(a)    = staked(a) + pending unstakes(a)
available(a) = balance(a) - locked(a)
```

`transfer`, `transferFrom`, `burn` and the two reward payouts all spend from
`available` only, so a staked amount cannot be moved, burned, or taken by an
approved spender. Read both numbers with `stakeOf`.

### Unstaking takes blocks, not two calls

`unstake` does not return tokens; it starts the unbonding delay:

```
stake 300           -> staked 300, available = balance - 300
unstake 100         -> staked 200, pending 100, STILL locked (available unchanged)
...unstakeBlocks pass...
claimUnstake        -> pending 0, the 100 is spendable again
```

Each request stores the block it matures at (`releaseBlock`), so a later
`setUnstakePeriod` never moves a request that is already unbonding.
`claimUnstake` releases every matured request and leaves the rest pending; it
aborts if nothing has matured yet. An account may have at most **8** pending
requests at a time — claim the matured ones to free a slot.

The period is `unstakeBlocks` from the init payload, default **28800** blocks
(~24h at Hive's 3s blocks), max 10512000 (~1 year). `setUnstakePeriod` changes
it later; 0 makes unstaking instant.

While an amount is unbonding it **goes on earning**: the tokens are still
locked and cannot be moved, so they keep accruing until their release block.
See the accrual section below for how that is priced.

### Rewards: how they accrue

Rewards are earned **per block**, not handed out by snapshot. The owner sets a
rate; the contract works out what each staker is owed for the blocks their
tokens were actually staked:

```
reward = staked x rateBps x blocks / (10000 x rewardPeriodBlocks)
```

So `rateBps` 1000 over one full period is 10% of the stake. The period defaults
to 201600 blocks (~1 week at Hive's 3s blocks) and is **fixed at init** — it is
the unit every accrual has been measured in since the contract started, so there
is no setter for it. Change the yield with `setRewardRate`, not the period.

This is what makes the awkward cases come out right, and each one is a test:

| Case | What happens |
|------|--------------|
| Staker leaves mid-period | Keeps every block it served; paid on the next payout |
| Payout is skipped a week | Accrual continues regardless; paying late pays the week |
| Staker arrives one block early | Earns one block, not a whole period |
| Payout runs twice | The second pays nothing — the first settled everyone |
| Stake too small to earn a token | The remainder carries forward until it is worth paying |
| Rate changes | Never retroactive: blocks already served keep the old price |

Under the hood a single global accumulator holds `SUM(rateBps x blocks)` and
every staker holds a checkpoint into it, so changing the rate is O(1) rather
than O(stakers), and the difference between two readings is the rate-time
between them however the rate moved in between.

An unbonding amount is a special case: it earns for its whole delay, priced at
the rate in force **when the unstake was requested**, and handed over at the
release block. Pricing it then is what lets it be exact — the accumulator cannot
be read at a block that has not happened yet.

### The reward pool

Both payouts spend from a **reward pool**, and nothing else. The owner funds it:

```json
{"action": "fundRewards",   "payload": {"amount": "50000"}}
{"action": "defundRewards", "payload": {"amount": "10000"}}
```

The pool is held as the balance of the reserved address **`reward_pool`**, not
in a separate counter. That means:

- `totalSupply` still equals the sum of all balances, and `balanceOf` reports
  the pool like any other holder. `stakingInfo.rewardPool` shows it too.
- **Anyone can top it up** with a plain `transfer` to `reward_pool`.
  `fundRewards` exists so the owner's own funding is checked and logged.
- Nothing can spend it but this contract. The node prefixes every
  `required_auths` entry with `hive:` as soon as it parses the L1 operation, and
  `msg.caller` is `required_auths[0]`, so a caller is always a prefixed address
  and a bare name can never be one. There is no key that signs for it.
- A payout's `transfer` log names `reward_pool` as the source, not the owner, so
  an indexer rebuilding balances from the logs stays consistent.

`fundRewards` spends the owner's **unlocked** balance: tokens the owner has
staked cannot be committed to the pool as well.

**The pool is a statement of intent, not an escrow.** `defundRewards` lets the
owner take it back, so a staker reading `rewardPool` should understand it as
"what the owner has set aside today", not "what is guaranteed". What it does
give you:

- A public runway. Divide `rewardPool` by the accrual and you know how many
  periods are covered — something nobody could see when payouts came from the
  owner's general balance.
- Payouts cannot be starved by the owner staking its own balance.
- One place to fund, for both `distributeRewards` and `payRewards`.

An unaffordable payout **loses nothing**. The whole batch aborts, which rolls
the settlement back with it, so the accrual is intact and the same call works
once the pool is topped up. The error says `Reward pool is short` rather than a
bare overdraft.

### Rewards: `setRewardRate`

Owner-only. Sets the yield in basis points per reward period:

```json
{"action": "setRewardRate", "payload": {"bps": 1000}}
```

0 stops accrual without disturbing anything already owed. 10000 (100% a period)
is the maximum. Emits `rewardRateChanged`.

### Rewards: `distributeRewards` (pays what has accrued)

Owner-only. Pays every staker what it has accrued, **out of the reward pool** —
it is a transfer, not a mint, so the supply does not change.

```json
{"action": "distributeRewards", "payload": {"start": 0, "count": 100}}
```

- There is no `bps` here. The rate lives in contract state, because a reward
  earned per block has to be priced by the rate in force when it was earned.
- Rewards arrive as free (unstaked) balance, not compounded into the stake.
- The owner's own stake is skipped — it cannot pay itself. That stake still
  accrues, so if ownership ever moves, the former owner is paid its backlog.
- **Safe to retry.** A second call settles no further blocks and so pays
  nothing; it aborts with `No rewards to distribute`.
- `start`/`count` page the staker list (`count: 0` means "to the end"). A paged
  run can still MISS a staker, because pruning a departed staker reorders the
  array — but a missed staker only waits, since its accrual is untouched and the
  next run pays it. **Being paid twice is not possible.**
- Emits one `transfer` per recipient plus a `rewardsDistributed` summary.

**Budget for it.** This is the most expensive call in the contract: about
**260 RC fixed + 460 RC per staker**, so 25 stakers costs ~11000 RC and 100
costs ~46000. RC is ledger HBD plus the 10000 free allowance minus frozen, so
paying a large set means holding HBD on L2 or paging the call. Check
`stakingInfo.stakers` for the count.

A departed staker stays in the set while it is still owed, and is dropped once
it is square — which is why `stakers` can exceed the number of accounts with a
live stake.

### Rewards: `payRewards` (explicit list)

Owner-only. Same debit rules, but the amounts are given rather than derived, and
receivers need not be stakers:

```json
{"action": "payRewards",
 "payload": {"payouts": [{"to": "hive:alice", "amount": "100"},
                         {"to": "hive:bob", "amount": "250"}]}}
```

The whole batch is refused if any row is invalid or the total exceeds the
reward pool. Emits one `transfer` per row plus a `rewardsPaid`
summary.

The contract caps a batch at 500 rows, but **you will hit two other limits
first**:

- **Cost**, roughly **180 RC fixed + 150 RC per row** — cheaper per head than
  `distributeRewards`, which has to read each staker out of state.
- **Op size**, if you submit the call as a Hive `custom_json`: a row is about
  37 bytes of JSON before escaping and the `json` field of a `custom_json` is
  capped at 8192 bytes, so a few hundred rows is as much as one L1 transaction
  will carry, envelope and escaping included. Check against your own submission
  path; the 500-row cap is a backstop, not a target.

### Authority and pause

Every staking action changes who owns what, so all of them require the
caller's **ACTIVE** authority — a posting-key call is rejected with
`active authority required`. That covers `stake`, `unstake`, `claimUnstake`,
`setUnstakePeriod`, `setRewardRate`, `distributeRewards` and `payRewards`; the queries need no
authority at all. `msg.caller` says WHO is calling, never WITH WHICH KEY, so
this check is the contract's job and not the node's — see `sdk/auth.go`.

One caller passes without a signature: a caller prefixed `contract:`. A
contract holds no Hive keys, and the authority of whoever started the call
chain was already checked by the contract doing the calling. In practice that
lets another contract stake the balance held at its own address, which is
intended — but it is the one path the tests cannot reach, for the reasons set
out in `test/staking_test.go`.

`stake`, `unstake`, `claimUnstake`, `distributeRewards` and `payRewards` are
blocked while the contract is paused; the queries are not.

### State keys

| Key                | Holds                                              |
|--------------------|----------------------------------------------------|
| `stk\|<account>`    | staked amount                                      |
| `unb\|<account>`    | unbonding queue, `<releaseBlock>:<amount>,...`     |
| `stake_total`      | total staked across all accounts                   |
| `unstake_blocks`   | configured period (absent = default)                |
| `rate_bps`         | current reward rate in basis points                 |
| `rate_period`      | blocks the rate is measured over (immutable)        |
| `rate_acc`         | accumulated rate-time, `SUM(rateBps * blocks)`      |
| `rate_acc_blk`     | block `rate_acc` was last folded forward at         |
| `acc\|<account>`    | `"<checkpoint>:<accrued numerator>"`                |
| `bal\|reward_pool`  | the reward pool — an ordinary balance, not a counter |
| `stakers_n`        | number of indexed stakers                           |
| `sidx\|<i>`         | staker address in slot i                           |
| `spos\|<account>`   | that account's slot + 1 (absent = not a staker)    |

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
tinygo build -gc=custom -scheduler=none -panic=trap -no-debug -target=wasm-unknown -o test/artifacts/main.wasm ./contract
```

## Test

```bash
go test ./test/...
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
│   ├── events.go          # Event emission
│   ├── staking.go         # Exported WASM functions for staking
│   ├── staking_accrual.go # Reward accrual: rate, accumulator, settlement
│   ├── staking_internal.go # Staking state, locking rules, staker index, events
│   └── staking_types.go   # Staking payloads/responses (hand-written tinyjson)
├── sdk/                   # VSC SDK bindings
├── test/
│   ├── basic_test.go      # Core token tests (init, mint, transfer, burn)
│   ├── allowance_test.go  # Allowance tests (approve, transferFrom)
│   ├── pausable_test.go   # Pause/unpause tests
│   ├── bigint_test.go     # Big integer arithmetic & overflow tests
│   ├── edge_cases_test.go # Edge cases & negative tests
│   ├── lifecycle_test.go  # Two end-to-end runs: ERC-20 surface, and staking
│   ├── staking_test.go    # Staking: locking, unbonding, rewards, events
│   ├── mintpolicy_test.go # burnIsFinal: circulating vs cumulative cap
│   ├── helpers_test.go    # Test utilities
│   └── artifacts/         # Compiled WASM
└── readme.md
```

## RC Consumption

| Function           | Avg RC |
|--------------------|--------|
| Queries            | 100    |
| unpause            | 100    |
| pause              | 106    |
| burn               | 146    |
| decreaseAllowance  | 166    |
| increaseAllowance  | 166    |
| approve            | 170    |
| changeOwner        | 183    |
| transfer           | 210    |
| mint               | 231    |
| transferFrom       | 373    |
| init               | 821    |

`changeOwner` now costs **138 RC** for a `hive:` name, **864 RC** for a
`contract:` id (a base58 checksum decode) and **1104 RC** for an EVM DID — the
`sdk.VerifyAddress` host call does real work for the non-Hive domains. The EVM
case exceeds the 100M gas ceiling every other call is held to. One-off per
handover. Note also that only a `hive:` account gets the 10,000 RC free tier: a
`contract:` or EVM owner must hold ledger HBD before it can act at all.

`init` costs **1498 RC (150M gas)** when it configures accrual — `rewardBps` and
`rewardPeriodBlocks` add four parsed fields, the seeded accumulator and a second
event. That is above the 100M gas ceiling every other call is held to, so budget
for it: the 821 above is a plain init.

Staking adds two state reads (`stk|`, `unb|`) to every debit, so `transfer`,
`transferFrom` and `burn` each cost about **28 RC more** than the figures above.
`mint` costs about **16 RC more**, for the cumulative `minted` counter (more for
very large amounts: a 37-digit mint pays ~120 RC for that write).

| Staking function      | Measured RC (median / max)                   |
|-----------------------|----------------------------------------------|
| stakingInfo, totalStaked | 100 (flat)                                |
| setUnstakePeriod      | 160 / 214                                    |
| defundRewards         | 315                                          |
| fundRewards           | 360 / 366                                    |
| stakeOf               | 206 / 372                                    |
| claimUnstake          | 283 / 590                                    |
| setRewardRate         | 318 / 393                                    |
| unstake               | 574 / 1249                                   |
| stake                 | 665 / 882                                    |
| distributeRewards     | **250 fixed + 460 per staker**               |
| payRewards            | **180 fixed + 150 per row**                  |

Measured against the test suite; 25 stakers in one `distributeRewards` cost
11015 RC, which is why `start`/`count` exist.

### Paged payouts

`distributeRewards` takes `{"start": n, "count": m}`, and **one page is capped at
100 stakers**. `count` is 100 by default; a larger `count` is *refused*, not
trimmed, so an operator who asks for 500 can never be told "done" after 100.

The cap is not a contract limit. A single call was driven to 1,000 stakers
(423k RC), 10,000 (4.24M RC) and 40,000 (17.0M RC) without a break, perfectly
linear. The cap exists so a payout can always be **dry-run**: the node caps
`rc_limit` at 100,000 on the `simulateContractCalls` GQL endpoint, and a payout
that cannot be simulated has to be broadcast blind.

Cost scales with the length of the account **names**, because each staker costs
two keyed state round-trips. Measured RC per staker:

| Account name | RC/staker | Fit under the 100k simulate cap |
|---|---|---|
| 8 chars (`hive:s01`) | 398 | 251 |
| 21 chars (`hive:` + the 16-char Hive max) | 502 | 199 |
| 59 chars (an EVM DID) | 806 | **124** |
| 128 chars | 1358 | 73 |
| 256 chars (`validateAddress` max) | 2383 | 41 |

100 clears the EVM-DID case with ~20% headroom, which covers every caller the
node actually produces (`hive:` + ≤16, a ≤59-char DID, or a 47-char `contract:`
id). 150 would not: 150 EVM-DID stakers cost 120,900 RC and cannot be simulated.

Sweeping a larger set is driven straight off the event, which now carries
**`next`** — where the following page starts, or `0` when the sweep is done:

```jsonc
{"type":"rewardsDistributed","attributes":{
  "by":"hive:tibfox","start":"0","paid":"100","skipped":"0","next":"100","total":"10000"}}
// then: {"start":100}  ->  ...,"paid":"20","next":"0",...   (done)
```

`paid + skipped` always equals the window size, so a page that reached the end
reports `next: 0`. Being missed by a page only delays a staker — their accrual is
untouched and the next sweep pays it — and being paid twice is structurally
impossible.

### Matured exits complete themselves

A payout **completes any matured exit it walks**, rather than leaving it waiting
to be claimed: the reward is folded in and the entry is dropped, which lifts the
lock. No tokens move — staking locks a balance in place, so an unstake completes
by deleting its entry, not by crediting anything.

So in the ordinary case a staker never has to claim at all. `claimUnstake` stays
the guaranteed "I want it now" path, because auto-release only fires when a
payout actually walks the account — which needs a non-zero rate, an owner still
distributing, and the account inside the page being processed. Each completed
exit emits its own `unstakeClaimed`, identical to a manual claim, and
`rewardsDistributed` carries a `freed` count.

This also closes a griefing vector. `pruneStaker` will not drop an account with
anything unbonding, so staking 1 token, unstaking it and never claiming used to
park a row in the staker index **permanently** — ~321 RC on every payout,
forever, bought for one token and two transactions. Such a row now cleans itself
up on the next payout. Note the related consequence: a page that freed an exit
but owed nothing still **succeeds**, because aborting on a zero total would roll
the cleanup back — and a parked row's reward is far below one token, which is
exactly the case the cleanup exists for.

Accrual is what makes the staking calls dearer than plain transfers: `stake`,
`unstake` and `claimUnstake` each settle the account first, and the payout
settles every staker it touches. The snapshot this replaced cost ~190 RC a
staker against ~460 now; that is the price of paying for blocks served instead
of for a position held at one instant.

**A warning for anyone re-measuring these.** A call that runs out of RC does not
fail loudly: it returns with its gas pinned at exactly the cycles it could
afford, which looks exactly like a clean measurement. Every per-staker figure in
this file was wrong once for that reason. The test helper `fundRC` deposits
ledger HBD to the payer before measuring; use it.
