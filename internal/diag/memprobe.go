// Package diag holds logging glue and an opt-in memory/frame probe.
package diag

import (
	"log"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	waLog "go.mau.fi/whatsmeow/util/log"
)

// Frames counts rendered frames; the probe logs and resets it.
var Frames atomic.Int64

// StartProbe logs heap and frame rate every 5s when WALITE_MEMLOG is set,
// to catch leaks and redraw loops.
func StartProbe() {
	if os.Getenv("WALITE_MEMLOG") == "" {
		return
	}
	go func() {
		for {
			time.Sleep(5 * time.Second)
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			log.Printf("mem heapInuse=%dMB sys=%dMB gc=%d frames/5s=%d", m.HeapInuse>>20, m.Sys>>20, m.NumGC, Frames.Swap(0))
		}
	}()
}

// WALogger forwards whatsmeow's warnings and errors to the standard logger.
type WALogger struct{ Module string }

func (l WALogger) Errorf(msg string, args ...any) { log.Printf("["+l.Module+" ERR] "+msg, args...) }
func (l WALogger) Warnf(msg string, args ...any)  { log.Printf("["+l.Module+" WARN] "+msg, args...) }
func (WALogger) Infof(string, ...any)             {}
func (WALogger) Debugf(string, ...any)            {}
func (l WALogger) Sub(module string) waLog.Logger { return WALogger{Module: l.Module + "/" + module} }
