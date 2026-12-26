# groundwork

[![CI](https://github.com/Izmno/groundwork/actions/workflows/ci.yml/badge.svg)](https://github.com/Izmno/groundwork/actions/workflows/ci.yml)

The groundwork for Go services: struct-driven environment configuration and a graceful process lifecycle.

`main` stays short. Configuration is one struct. `app` runs the process and stops it again.

```go
func main() {
	if err := run(); err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := conf.Load[Config](conf.Prefix("orders"))
	if err != nil {
		return err
	}
	// use cfg
	slog.Info("orders", "port", cfg.Port)
	a := app.New()
	return a.Run(context.Background())
}

type Config struct {
	Port     int           `default:"8080"`
	LogLevel slog.Level    `default:"info"`
	Timeout  time.Duration `default:"5s"`
	DB       struct {
		URL string `conf:"required,secret"`
	}
}
```

The module depends only on the standard library. It supports the two most recent Go releases.

## Install

```bash
go get github.com/Izmno/groundwork
```

## conf

`conf` loads environment variables into a struct: one struct, one call, one error.

```go
type Config struct {
	Port     int           `default:"8080"`
	LogLevel slog.Level    `default:"info"`
	Timeout  time.Duration `default:"5s"`
	DB       struct {
		URL string `conf:"required,secret"`
	}
}

cfg, err := conf.Load[Config](conf.Prefix("orders"))
if err != nil {
	log.Fatal(err)
}
```

```shell
ORDERS_PORT=9090 ORDERS_DB_URL=postgres://db/orders ./orders
Port 9090
LogLevel INFO
Timeout 5s
DB URL postgres://db/orders

./orders
conf: 1 problem
  - ORDERS_DB_URL (DB.URL): required variable is not set
```

- **Names:** prefix + field path in `UPPER_SNAKE_CASE` (`DB.URL` → `ORDERS_DB_URL`). Override one with `env:"NAME"`.
- **Values:** a set variable wins, then `default`, then the zero value.
- **`required`** fails when the variable is unset. **`secret`** masks the value in errors and also reads `NAME_FILE`.
- **Mistakes fail loudly:** every problem is reported at once, at startup.

## Going further

### Testing with a map source

Tests call `Load` with `FromMap` and the same prefix as the program. The map replaces the process environment for that call, so a test does not change variables for anything else and can run in parallel.

### Checking the schema in a test

`Describe` lists every variable `Load` would read. A test can assert on the names, defaults, and flags.

### Validation

Add `Validate() error` on a configured type. `Load` calls it after values are decoded and reports the error with any other problems.

### Generating docs

`Markdown` renders a table of the variables. `DotEnv` renders a `.env.example`. Both use the same names as `Load`.

### Custom types

`WithDecoder` registers a parser for a Go type. A type can instead implement `encoding.TextUnmarshaler`. `Load` uses that parser for the field.

### Strict mode

`Strict` reports variables under the prefix that match no field, which catches typos. With no prefix, use it together with `FromMap`. The process environment contains many unrelated names.

The `env` tag is a closed list: an absent tag, `env:"NAME"`, `env:"/NAME"`, `env:"-"`, and `env:",inline"`. The name before the comma in `env:",inline"` may be blank. Any other env value, including an empty one, is a tag problem.

## app

A `Service` starts and, later, stops. `Start` returns when the service is ready; its work continues on its own goroutines. `Stop` returns when it has drained. `RunFunc` adapts a function that blocks until its context is canceled. `SimpleService` builds a service from inline functions, so a small service does not need its own type. `StartFunc` is called by `Start` and `StopFunc` by `Stop`. A nil function does nothing and returns nil, and the zero value is a valid service that does nothing. `Name` is used in log lines and in start and stop errors. An empty name is reported as `service`.

`StartFunc` receives the context passed to `Start`. With a start timeout, that context has the deadline and is canceled when `Start` returns, so it can be used to become ready (for example to connect) and not for work that continues afterwards. `StopFunc` receives this service's stop context and deadline, which is not the context passed to `Start`. A method such as `Shutdown(context.Context) error` can be passed as `StopFunc`. `StopFunc` should return when that context is canceled. A call that is still running after the deadline and the extra wait is abandoned, and shutdown continues.

Opening a client when the service starts, and closing it when the service stops:

```go
func register(a *app.App, cfg dbConfig, srv *http.Server) {
	var db *sql.DB
	a.Add(app.SimpleService{
		Name: "db",
		StartFunc: func(ctx context.Context) (err error) {
			if db, err = sql.Open("pgx", cfg.DB.URL); err != nil {
				return err
			}
			return db.PingContext(ctx)
		},
		StopFunc: func(context.Context) error { return db.Close() },
	})

	a.Add(app.SimpleService{Name: "http", StopFunc: srv.Shutdown})
}

type dbConfig struct {
	DB struct {
		URL string
	}
}
```

`Dependency` opens a client in `Start` and closes it in `Stop`. Register it before the services that use the client, so it is open when they start. `open` and `ping` see the context passed to `Start`, so a start timeout and a canceled startup apply to the dial and the first check. `close` sees the context passed to `Stop`, including that service's deadline. `Get` returns the client after `Start` has succeeded. It returns `ErrNotOpen` before that, and again once `Stop` is closing the client. `Ping` is that same check as a `func(context.Context) error`, with the deadline the caller passes, which is what a readiness handler calls.

```go
db := app.Dependency("db",
    func(ctx context.Context) (*sql.DB, error) {
        return sql.Open("postgres", dsn)
    },
    func(ctx context.Context, client *sql.DB) error {
        return client.PingContext(ctx)
    },
    func(_ context.Context, client *sql.DB) error {
        return client.Close()
    },
)
a.Add(db)

client, err := db.Get()
```

`sql.Open` does not dial. A constructor that does, and takes a context, belongs in `open` so the start deadline covers it. A nil `ping` means the opened client is ready. A nil `close` means nothing is released. `Dependency` does not retry a failed dial. `open` and `ping` run inside `Start`, which is where a retry sees the start context.

`WithStartTimeout` limits how long each `Start` and startup hook may take. The context passed to `Start` ends with that deadline, so a goroutine that should keep running derives its own with `context.WithoutCancel`. `RunFunc` already does. A `Start` that misses the deadline and later returns nil is stopped.

Services start in registration order and stop in reverse. A start error stops the sequence and stops what already started. A stop error does not skip the rest. Each service gets its own stop deadline (15s by default, or `StopTimeout()` on the service), so one slow `Stop` cannot use up the others.

A `Stop` that is still running at its deadline is a timeout (`context.DeadlineExceeded`). The next service is not stopped yet. `Run` waits that same duration again for the call to return. `RunFunc` stays inside that wait until its function returns, so a slow flush can finish and the reverse order still holds. The worst case for one service is twice its stop deadline. If the call is still running after the extra wait, `Run` logs it, returns `ErrStopAbandoned`, and goes on to the next service. A stuck `Stop` cannot hold shutdown open forever. With no stop deadline, `Run` waits until the call returns.

`Run` returns when the context is canceled, `SIGINT`/`SIGTERM` arrives, or a service fails. Signals are watched from the start of `Run`, so a signal or a canceled context during startup cancels the in-flight `Start` or hook, stops services that already started, and returns `ErrStartupAborted`. After the app is running, those same events are a clean shutdown. Failure includes a runner's error, a recovered panic, and `app.Fail` / `app.Go`. A second signal exits the process. `WithDrainDelay` moves the state to `draining` before anything is stopped, which is the hook a readiness probe would use. Canceling the context or a signal during that wait ends it early; the request that started the shutdown does not. `State()` reports the phase. The context passed to `Stop` keeps the caller's values and is not already canceled.

```go
func run(ctx context.Context) error {
	a := app.New(
		app.WithStopTimeout(20*time.Second),
		app.WithDrainDelay(5*time.Second),
	)
	a.Add(app.RunFunc("worker", func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}))
	return a.Run(ctx)
}
```

An integration package returns an `app.Option` and registers its service inside it, so `main` can enable it in one argument to `app.New`.

## Layout

| Package | Role |
| --- | --- |
| `conf` | Environment configuration. |
| `app` | Start, run, and stop. |
| `app/apptest` | Test helper that waits until the app is running. |

Reflection helpers live in `internal/`.

## License

MIT. Copyright 2026 Simon De Meyere.
