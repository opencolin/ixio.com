package tui

import "sync/atomic"

// g on the Agents page is "start Claude Code on this": the terminal closes
// its screen, and the caller (cli) starts Claude Code through the gateway
// once the terminal is its own again, which it can't while the screen is up.
// Magpie's screen only picked models, and anyone who didn't know `claude
// run` was left asking where to start the agent.
var launchClaude atomic.Bool

// LaunchRequested says the screen was left to start Claude Code.
func LaunchRequested() bool { return launchClaude.Load() }
