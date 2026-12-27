package store

import (
	"os/exec"
	"sync"
	"testing"
)

// A program that is being started has a copy of all open files for a moment. It must
// not keep the lock of a change that is over.
func TestStartingAProgramDoesNotKeepTheLock(t *testing.T) {
	var starting sync.WaitGroup
	stop := make(chan struct{})
	for range 2 {
		starting.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := exec.Command("true").Run(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	defer starting.Wait()
	defer close(stop)
	s := Store{Root: t.TempDir()}
	for i := range 3000 {
		done, err := s.begin()
		if err != nil {
			t.Fatalf("change %d: %v", i+1, err)
		}
		done()
	}
}
