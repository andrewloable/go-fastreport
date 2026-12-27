package engine

import (
	"reflect"
	"testing"

	"github.com/andrewloable/go-fastreport/reportpkg"
)

// A handler may register new handlers while the queue is being processed.
func TestOnStateChanged_HandlerAddsHandlers(t *testing.T) {
	e := New(reportpkg.NewReport())
	var fired []string
	add := func(name string) func() { return func() { fired = append(fired, name) } }
	e.AddDeferredHandler(EngineStatePageFinished, func() {
		fired = append(fired, "1")
		e.AddDeferredHandler(EngineStatePageFinished, add("new1"))
		e.AddDeferredHandler(EngineStatePageFinished, add("new2"))
	})
	e.AddDeferredHandler(EngineStatePageFinished, add("2"))
	e.AddDeferredHandler(EngineStatePageFinished, add("3"))

	e.OnStateChanged(nil, EngineStatePageFinished)
	if want := []string{"1", "2", "3"}; !reflect.DeepEqual(fired, want) {
		t.Errorf("first event fired %v, want %v", fired, want)
	}
	fired = nil
	e.OnStateChanged(nil, EngineStatePageFinished)
	if want := []string{"new1", "new2"}; !reflect.DeepEqual(fired, want) {
		t.Errorf("second event fired %v, want %v", fired, want)
	}
}
