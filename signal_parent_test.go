//go:build unix

package app

import (
	"context"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// The caller often owns a signal.NotifyContext of its own and passes it to
// Run. One signal then reaches both, in either order, and must still count as
// the first one.
func TestOneSignalWithNotifyContextIsNotForced(t *testing.T) {
	for range 200 {
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGUSR1)
		forced := make(chan struct{}, 1)
		a := New("t", WithSignals(syscall.SIGUSR1),
			WithForceQuit(func() { forced <- struct{}{} }))
		a.OnStart(func(context.Context) error {
			return syscall.Kill(syscall.Getpid(), syscall.SIGUSR1)
		})
		a.OnStop(func(context.Context) error {
			time.Sleep(time.Millisecond)
			return nil
		})
		err := a.Run(ctx)
		stop()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-forced:
			t.Fatal("a single signal was taken for a repeated one")
		default:
		}
	}
}

// A second signal still forces the exit, whoever cancelled the run first.
func TestSecondSignalForcesQuit(t *testing.T) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGUSR1)
	defer stop()
	forced := make(chan struct{}, 1)
	first := make(chan struct{})
	a := New("t", WithSignals(syscall.SIGUSR1),
		WithForceQuit(func() { forced <- struct{}{} }))
	a.OnStart(func(ctx context.Context) error {
		go func() {
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGUSR1)
			close(first)
		}()
		return nil
	})
	a.OnStop(func(context.Context) error {
		<-first
		// Equal signals coalesce while one is pending, so repeat it until
		// the watcher has seen two.
		deadline := time.After(5 * time.Second)
		for {
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGUSR1)
			select {
			case <-forced:
				return nil
			case <-deadline:
				t.Error("the second signal did not force the exit")
				return nil
			case <-time.After(5 * time.Millisecond):
			}
		}
	})
	if err := a.Run(ctx); err != nil {
		t.Fatal(err)
	}
}
