package runtimesettings

import "time"

// Limits of the async function call queue.
const (
	KeyFunctionQueuePerFunction    = "functions.queue_per_function"
	KeyFunctionQueueHeldMax        = "functions.queue_held_max"
	KeyFunctionQueueHoldMaxAge     = "functions.queue_hold_max_age"
	KeyFunctionQueuePauseTimeouts  = "functions.queue_pause_after_timeouts"
	KeyFunctionQueueProbeInterval  = "functions.queue_probe_interval"
	KeyFunctionQueueAttentionAfter = "functions.queue_attention_after"
)

func init() {
	// ref: 5a413a33bf8a
	Register(Definition{
		Key: KeyFunctionQueuePerFunction, Category: CategoryDeploys, Kind: KindInt, Default: "1",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 64),
		Title:       "Queued calls sent at once per function",
		Description: "How many queued calls of one function may run at the same time, from 1 to 64. One queue worker always stays free for other functions, so with 2 workers (the default) a value above 1 has no effect.",
	})
	Register(Definition{
		Key: KeyFunctionQueueHeldMax, Category: CategoryDeploys, Kind: KindInt, Default: "0",
		Apply: ApplyLive, CheckValue: intRangeCheck(0, 100000),
		Title:       "Held calls kept per function",
		Description: "How many calls wait for a held function before the oldest are moved to the dead letters, from 0 to 100000. 0 follows the queue limit per function, so none are given up for their number. Not applied during a deploy or a short pause after timeouts.",
	})
	Register(Definition{
		Key: KeyFunctionQueueHoldMaxAge, Category: CategoryDeploys, Kind: KindDuration, Default: "72h",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 30*24*time.Hour),
		Title:       "Longest a held call waits",
		Description: "A held call received longer ago than this is moved to the dead letters, from 1m to 720h.",
	})
	Register(Definition{
		Key: KeyFunctionQueuePauseTimeouts, Category: CategoryDeploys, Kind: KindInt, Default: "3",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Timeouts before delivery pauses",
		Description: "After this many timeouts in a row, queued calls of a function are held and one is tried from time to time, from 1 to 100.",
	})
	Register(Definition{
		Key: KeyFunctionQueueProbeInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "5m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, 24*time.Hour),
		Title:       "Paused function probe interval",
		Description: "How often one queued call is tried while delivery is paused after timeouts, from 10s to 24h.",
	})
	Register(Definition{
		Key: KeyFunctionQueueAttentionAfter, Category: CategoryDeploys, Kind: KindDuration, Default: "1h",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 30*24*time.Hour),
		Title:       "Held calls warning after",
		Description: "How long the oldest held call may wait before it is listed under needs attention, from 1m to 720h.",
	})
}
