package matrix

import (
	"fmt"
	"sync"
	"testing"
)

// TestMatrixHeader_ConcurrentBuild builds independent MatrixHeader trees from
// several goroutines. Nothing is shared between them, so this must be safe;
// run under -race to catch per-instance state kept in package-level maps.
func TestMatrixHeader_ConcurrentBuild(t *testing.T) {
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			h := NewMatrixHeader()
			h.Descriptors = []*HeaderDescriptor{NewHeaderDescriptor("[X]")}
			h.Descriptors[0].HeaderExt().TemplateCell = nil
			for i := 0; i < 50; i++ {
				item := h.Find([]any{fmt.Sprintf("g%d-v%d", g, i)}, true, i)
				if ItemIndex(item) < 0 {
					t.Errorf("g%d: item %d got no index", g, i)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
