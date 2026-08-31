package barcode

import (
	"sync"
	"testing"
)

// TestDataMatrix_ConcurrentPlacement encodes DataMatrix barcodes from several
// goroutines. Run under -race to catch unsynchronized shared placement state.
func TestDataMatrix_ConcurrentPlacement(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if got := dmDoPlacement(12, 12); len(got) != 144 {
					t.Errorf("placement length = %d, want 144", len(got))
					return
				}
			}
		}()
	}
	wg.Wait()
}
