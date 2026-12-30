# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.4] - 2026-12-31

- One shutdown signal no longer forces the exit when the caller passes its own `signal.NotifyContext` to `Run`. The same signal cancelled the parent context first, was then read as a repeated one and ended the process with code 130 before the components had stopped. The force-quit action now runs on the second signal received, whatever cancelled the run. If shutdown began without a signal, the first signal no longer forces the exit either; send it twice.

## [1.0.3] - 2026-12-29

- A start that fails no longer hides a fatal error another component reported before it. `Run` returns both, whether the failure came from a start hook, from `Start` or from an earlier fatal error.
- The tests build on Windows again.

## [1.0.2] - 2026-12-29

- A shutdown signal or parent cancellation that arrives during startup now ends it: the remaining start hooks and components are not started, and the ones already running are stopped. They used to be started with a cancelled context and stopped right after.
- A fatal error that a component reports in the instant shutdown begins for another reason is no longer lost. `Run` returns it in place of reporting a clean exit.

## [1.0.1] - 2026-11-26

Honor server TLS settings and report shutdown failures.

Cover TLS startup and worker drain errors.

## [1.0.0] - 2026-10-18

Publish the existing lifecycle API as version 1.0.0. The v1 release keeps the existing import path and public API. Future incompatible changes require a new major version.

## [0.2.0] - 2026-07-12

### Added
- `WithForceQuit(fn)` overrides what happens on a second shutdown signal (the
  default still calls `os.Exit(130)`), so an app can run its own last-resort
  cleanup and the behavior is testable.

### Fixed
- `Use`, `OnStart` and `OnStop` now ignore a call made after `Run` has started
  (with a logged warning) instead of racing the slices `Run` reads.
- `stopBounded` no longer spawns a goroutine when the shutdown deadline is
  already spent, so a stop hook or component that ignores its context cannot
  leak a goroutine that outlives `Run`; stop hooks are skipped loudly once the
  deadline is exceeded.
- The `Worker` and `HTTPServer` components reject a second `Start` instead of
  overwriting their internal state, so direct (non-App) use cannot orphan the
  first goroutine or listener.
- The `HTTPServer` component's lifecycle flags are guarded by a mutex, so direct
  concurrent `Start`/`Stop` is no longer a data race.

## [0.1.0]

First release: the lifecycle core (ordered start, signal-aware wait, graceful
reverse shutdown) with HTTPServer, Worker and Closer components, on the standard
library.
