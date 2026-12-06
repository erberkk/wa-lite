package win32

import "runtime/debug"

// TrimMemory hands freed Go heap back to the OS. (Forcing the whole working
// set out was tried and made the window stall when it came back to the front.)
func TrimMemory() { debug.FreeOSMemory() }
