package job

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
	"time"
)

// The runtime line carries the pool's numbers, the timer and server counts
// as given, and the process's own goroutine and memory figures.
func TestRuntimeJobLogs(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	pool := func() PoolStats {
		return PoolStats{Total: 3, Acquired: 1, Idle: 2, Max: 10, Waits: 4, WaitTime: 1500 * time.Microsecond}
	}
	j := runtimeJob(pool, fakeTimers(5), &fakeGateway{guilds: 7}, log)
	if err := j.Run(t.Context()); err != nil {
		t.Fatal(err)
	}

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log output %q isn't one JSON line: %v", buf.String(), err)
	}
	if line["msg"] != "job: runtime" {
		t.Errorf("msg = %v, want job: runtime", line["msg"])
	}
	want := map[string]float64{
		"pool_total": 3, "pool_acquired": 1, "pool_idle": 2, "pool_max": 10,
		"pool_waits": 4, "timers": 5, "guilds": 7,
	}
	for key, v := range want {
		if line[key] != v {
			t.Errorf("%s = %v, want %v", key, line[key], v)
		}
	}
	// A time.Duration is logged as nanoseconds in JSON; 1.5 ms rounds to 2 ms.
	if line["pool_wait"] != float64(2*time.Millisecond) {
		t.Errorf("pool_wait = %v, want 2ms", line["pool_wait"])
	}
	for _, key := range []string{"goroutines", "heap_mb", "sys_mb"} {
		if v, ok := line[key].(float64); !ok || v <= 0 {
			t.Errorf("%s = %v, want a positive number", key, line[key])
		}
	}
}
