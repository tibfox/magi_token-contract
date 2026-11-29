package main

import (
	"strings"
	// the custom-GC runtime must be linked in by the main package (the sdk
	// package stays free of module-local imports so it can be copied verbatim)
	_ "magi_token/runtime"

	"magi_token/sdk"
)

// ========================================
// MAGI Token Contract (ERC-20 Based)
// ========================================

func main() {
	// placeholder function
}

// =========================
// Initialization Functions
// =========================

// isInit returns true if the token has been initialized.
func isInit() bool {
	i := sdk.StateGetObject("isInit")
	if i == nil {
		return false
	}
	return *i != ""
}

// assertInit aborts execution if token has not been initialized.
func assertInit() {
	if !isInit() {
		sdk.Abort("Token not initialized")
	}
}

// getOwner returns the contract owner address and whether caller is the owner.
// activeCaller is msg.caller, required to have signed with ACTIVE authority
// (NEW-GW-3 contract sibling, audit 2026-11 row 103 / fix 11.3b): a
// POSTING-only call (required_auths empty, caller in required_posting_auths)
// passes the node's caller check, so without this any dApp holding a user's
// posting key could transfer the user's tokens or approve a spender. A
// contract caller ("contract:...", a nested call) is governed by the
// contract that made the call. Mirrors the BTC/EVM mapping checkAuth.
func activeCaller() *string {
	caller := sdk.GetEnvKey("msg.caller")
	if caller == nil {
		return nil
	}
	if strings.HasPrefix(*caller, "contract:") {
		return caller
	}
	for _, a := range sdk.GetEnv().Sender.RequiredAuths {
		if string(a) == *caller {
			return caller
		}
	}
	sdk.Abort("active authority required (posting authority cannot move tokens or change the token)")
	return nil
}

func getOwner() (string, bool) {
	i := sdk.StateGetObject("owner")
	if i == nil {
		return "", false
	}
	if *i == "" {
		return "", false
	}
	caller := activeCaller()
	if caller == nil {
		return *i, false
	}
	return *i, *i == *caller
}

// =========================
// Pausable Functions
// =========================

// isPaused returns true if the contract is paused.
func isPaused() bool {
	p := sdk.StateGetObject("paused")
	if p == nil {
		return false
	}
	return *p == "1"
}

// assertNotPaused aborts execution if contract is paused.
func assertNotPaused() {
	if isPaused() {
		sdk.Abort("Contract is paused")
	}
}
