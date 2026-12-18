package main

import (
	"magi_token/sdk"
	"math/big"

	"github.com/CosmWasm/tinyjson/jwriter"
)

// ==========================================
// MAGI Token - Event Emission (tinyjson)
// ==========================================

// ==================
// Generic Event
// ==================

// emitEvent writes one {"type":...,"attributes":{...}} log. Attributes are
// ordered string pairs: amounts, heights and flags are strings, like every
// other value this contract emits.
func emitEvent(eventType string, attrs [][2]string) {
	w := jwriter.Writer{}
	w.RawString(`{"type":`)
	w.String(eventType)
	w.RawString(`,"attributes":{`)
	for i, kv := range attrs {
		if i > 0 {
			w.RawByte(',')
		}
		w.String(kv[0])
		w.RawByte(':')
		w.String(kv[1])
	}
	w.RawString(`}}`)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ==============
// Init Event
// ==============

func emitInit(owner, name, symbol string, decimals int, maxSupply *big.Int) {
	event := InitEvent{
		Type: "init_magi_token",
		Attributes: InitAttributes{
			Owner:     owner,
			Name:      name,
			Symbol:    symbol,
			Decimals:  decimals,
			MaxSupply: maxSupply,
		},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ==================
// Transfer Event
// ==================

func emitTransfer(from string, to string, amount *big.Int) {
	event := TransferEvent{
		Type:       "transfer",
		Attributes: TransferAttributes{From: from, To: to, Amount: amount},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ======================
// Approval Event
// ======================

func emitApproval(owner string, spender string, amount *big.Int) {
	event := ApprovalEvent{
		Type:       "approval",
		Attributes: ApprovalAttributes{Owner: owner, Spender: spender, Amount: amount},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ======================
// Owner Change Event
// ======================

func emitOwnerChange(previousOwner, newOwner string) {
	event := OwnerChangeEvent{
		Type:       "ownerChange",
		Attributes: OwnerChangeAttributes{PreviousOwner: previousOwner, NewOwner: newOwner},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ======================
// Pause Events
// ======================

func emitPaused(by string) {
	event := PausedEvent{
		Type:       "paused",
		Attributes: PausedAttributes{By: by},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}

// ======================
// Mint Policy Event
// ======================

// emitBurnPolicy is emitted by init only when the deployment opts into final
// burns, so a default deployment's log output is unchanged.
func emitBurnPolicy(by string, burnIsFinal bool) {
	value := "false"
	if burnIsFinal {
		value = "true"
	}
	emitEvent("burnPolicy", [][2]string{{"by", by}, {"burnIsFinal", value}})
}

func emitUnpaused(by string) {
	event := UnpausedEvent{
		Type:       "unpaused",
		Attributes: UnpausedAttributes{By: by},
	}
	w := jwriter.Writer{}
	event.MarshalTinyJSON(&w)
	sdk.Log(string(w.Buffer.BuildBytes()))
}
