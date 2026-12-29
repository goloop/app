package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPServerUsesTLSConfig(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	server := &http.Server{
		Addr:      "127.0.0.1:0",
		TLSConfig: fixture.TLS.Clone(),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil {
				t.Error("request arrived in clear text")
			}
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	service := HTTPServer("tls", server).(*httpComponent)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer service.Stop(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+service.ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := fixture.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestWorkerReportsDrainError(t *testing.T) {
	want := errors.New("could not drain")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service := Worker("queue", func(ctx context.Context) error {
		<-ctx.Done()
		return want
	})
	if err := service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if err := service.Stop(stopCtx); !errors.Is(err, want) {
		t.Fatalf("Stop returned %v, want %v", err, want)
	}
}

type countingComponent struct {
	name    string
	onStart func()
	starts  *atomic.Int32
	stops   *atomic.Int32
}

func (c countingComponent) Name() string { return c.name }
func (c countingComponent) Start(context.Context) error {
	c.starts.Add(1)
	if c.onStart != nil {
		c.onStart()
	}
	return nil
}
func (c countingComponent) Stop(context.Context) error {
	c.stops.Add(1)
	return nil
}

// A shutdown request that arrives during startup must end startup: nothing
// more is started, and what did start is stopped.
func TestShutdownRequestEndsStartup(t *testing.T) {
	var starts, stops atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := New("x")
	a.Use(countingComponent{name: "first", starts: &starts, stops: &stops})
	a.Use(countingComponent{name: "second", onStart: cancel, starts: &starts, stops: &stops})
	for _, name := range []string{"third", "fourth"} {
		a.Use(countingComponent{name: name, starts: &starts, stops: &stops})
	}
	if err := a.Run(ctx); err != nil {
		t.Fatalf("Run = %v, want a clean shutdown", err)
	}
	if starts.Load() != 2 || stops.Load() != 2 {
		t.Fatalf("%d started and %d stopped, want 2 and 2", starts.Load(), stops.Load())
	}
	states := a.Status().Components
	if states[0].State != StateStopped || states[2].State == StateRunning || states[2].State == StateStopped {
		t.Fatalf("states: %+v", states)
	}
}

func TestShutdownRequestSkipsStartHooks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var second, stopHook, starts, stops atomic.Int32
	a := New("x")
	a.OnStart(func(context.Context) error { cancel(); return nil })
	a.OnStart(func(context.Context) error { second.Add(1); return nil })
	a.OnStop(func(context.Context) error { stopHook.Add(1); return nil })
	a.Use(countingComponent{name: "c", starts: &starts, stops: &stops})
	if err := a.Run(ctx); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if second.Load() != 0 || starts.Load() != 0 || stopHook.Load() != 1 {
		t.Fatalf("second hook ran %d times, components started %d, stop hooks ran %d", second.Load(), starts.Load(), stopHook.Load())
	}
}

// A worker that fails in the instant shutdown begins for another reason must
// not have its error lost: Run reports it whichever of the two it saw first.
func TestWorkerErrorSurvivesConcurrentShutdown(t *testing.T) {
	boom := errors.New("boom")
	for i := 0; i < 300; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		trigger := make(chan struct{})
		a := New("x", WithLogger(silent{}))
		a.Use(Worker("w", func(context.Context) error {
			<-trigger
			return boom // not caused by the shutdown
		}))
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()
		for a.Status().Components[0].State != StateRunning {
			time.Sleep(10 * time.Microsecond)
		}
		go cancel()
		close(trigger)
		if err := <-done; !errors.Is(err, boom) {
			t.Fatalf("run %d: Run = %v, want the worker error", i, err)
		}
	}
}

type silent struct{}

func (silent) Info(string, ...any)  {}
func (silent) Error(string, ...any) {}

// A failed start does not hide the fatal error another component reported
// before it: both reach the caller.
func TestStartFailureKeepsEarlierFatalError(t *testing.T) {
	workerErr, bindErr := errors.New("worker failed"), errors.New("bind failed")
	begun, reported := make(chan struct{}), make(chan struct{})
	a := New("x", WithLogger(silent{}))
	a.Use(Worker("w", func(context.Context) error {
		<-begun // fail while the next component is starting
		defer close(reported)
		return workerErr
	}))
	a.Use(failingStart{begun: begun, wait: reported, err: bindErr})
	err := a.Run(context.Background())
	if !errors.Is(err, bindErr) || !errors.Is(err, workerErr) {
		t.Fatalf("Run = %v, want both errors", err)
	}
}

// The same holds when a start hook is what fails.
func TestHookFailureKeepsFatalError(t *testing.T) {
	early, hookErr := errors.New("reported early"), errors.New("hook failed")
	a := New("x", WithLogger(silent{}))
	a.OnStart(func(ctx context.Context) error { Fatal(ctx, early); return nil })
	a.OnStart(func(context.Context) error { return hookErr })
	err := a.Run(context.Background())
	if !errors.Is(err, hookErr) || !errors.Is(err, early) {
		t.Fatalf("Run = %v, want both errors", err)
	}
}

type failingStart struct {
	begun, wait chan struct{}
	err         error
}

func (failingStart) Name() string { return "failing" }
func (f failingStart) Start(context.Context) error {
	close(f.begun)
	<-f.wait
	// The worker has returned; give its error the moment it needs to be
	// handed over before this start fails.
	time.Sleep(20 * time.Millisecond)
	return f.err
}
func (failingStart) Stop(context.Context) error { return nil }
