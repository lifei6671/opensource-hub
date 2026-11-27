package media

import (
	"bytes"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// Measures Go live heap, not total process RSS or CGO allocations. Run without -race for sizing.
func TestMaxPixelUploadHeapPeak(t *testing.T) {
	u, _ := uploadFixture(t)
	input := imageData(t, 4000, 4000)
	runtime.GC()
	var baseline runtime.MemStats
	runtime.ReadMemStats(&baseline)
	var peak atomic.Uint64
	peak.Store(baseline.HeapAlloc)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				for p := peak.Load(); m.HeapAlloc > p && !peak.CompareAndSwap(p, m.HeapAlloc); p = peak.Load() {
				}
			}
		}
	}()
	m, err := u.Upload(t.Context(), bytes.NewReader(input), "screenshots", "maximum pixel fixture", 1)
	close(stop)
	<-done
	if err != nil || m.Width != 1600 || m.Height != 1600 {
		t.Fatalf("maximum accepted input: %+v %v", m, err)
	}
	delta := peak.Load() - baseline.HeapAlloc
	t.Logf("16 MP PNG sampled live Go heap: baseline %.2f MiB, peak %.2f MiB, delta %.2f MiB", float64(baseline.HeapAlloc)/(1<<20), float64(peak.Load())/(1<<20), float64(delta)/(1<<20))
	if delta > 384<<20 {
		t.Fatalf("single-image live heap exceeded 384 MiB budget: %d", delta)
	}
}
