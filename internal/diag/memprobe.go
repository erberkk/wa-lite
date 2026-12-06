// Package diag holds logging glue and an opt-in memory/frame probe.
package diag

import (
	"log"
	"os"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync/atomic"
	"time"

	waLog "go.mau.fi/whatsmeow/util/log"
)

// Frames counts rendered frames; the probe logs and resets it.
var Frames atomic.Int64

// StartProbe logs heap and frame rate every 5s when WALITE_MEMLOG is set,
// to catch leaks and redraw loops. If its value is a path ending in .pprof, a
// heap profile is written there after a minute.
func StartProbe() {
	if os.Getenv("WALITE_MEMLOG") == "" {
		return
	}
	go func() {
		n := 0
		for {
			time.Sleep(5 * time.Second)
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if n++; n == 12 && strings.HasSuffix(os.Getenv("WALITE_MEMLOG"), ".pprof") { // after a minute: heap profile for `go tool pprof -sample_index=inuse_space`
				if f, err := os.Create(os.Getenv("WALITE_MEMLOG")); err == nil {
					pprof.Lookup("heap").WriteTo(f, 0)
					f.Close()
				}
			}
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
