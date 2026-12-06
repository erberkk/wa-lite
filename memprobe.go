package main

import (
	"os"
	"runtime"
	"sync/atomic"
	"time"
)

var frames atomic.Int64

// WALITE_MEMLOG=1 logs heap and frames per interval, to catch leaks and redraw loops.
func init() {
	if os.Getenv("WALITE_MEMLOG") == "" {
		return
	}
	go func() {
		for {
			time.Sleep(5 * time.Second)
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			logf("mem heapInuse=%dMB sys=%dMB gc=%d frames/5s=%d", m.HeapInuse>>20, m.Sys>>20, m.NumGC, frames.Swap(0))
		}
	}()
}
