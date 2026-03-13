# go-sql-server-gui

Browser-based SQL Server GUI built from the `go-query` execution flow.

## Example Screen

![Example screen](docs/example-screen.svg)

## Features

- Query window with `auto`, `query`, and `exec` modes
- Result window with result-set tabs, summary, and messages
- Config window for saving multiple SQL Server connections
- Object explorer for schemas, tables, views, and procedures
- `.env` import compatible with the original `go-query` BRIVA format

## Run

```powershell
go run ./cmd/go-sql-server-gui
```

The app starts a local web server on `127.0.0.1` and opens your browser automatically.

## Saved Connections

Profiles are stored in the user config directory as `go-sql-server-gui/connections.json`.
They are local to each machine and are not tracked by Git.
