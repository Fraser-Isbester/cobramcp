# cobramcp

Bridge a [cobra](https://github.com/spf13/cobra) command tree to an [MCP](https://modelcontextprotocol.io/) server. Every leaf command with `RunE` becomes an MCP tool automatically.

## Install

```
go get github.com/fraser-isbester/cobramcp
```

## Quick start

Add a single `mcp` subcommand to your CLI:

```go
root.AddCommand(cobramcp.Command("mycli", "1.0.0", newRootCmd))
```

Then run it:

```
mycli mcp
```

The MCP server starts on stdio, exposing every leaf command as a tool. Flags become tool parameters; positional arguments are passed via an `args` string parameter.

## Options

```go
cobramcp.New("mycli", "1.0.0", newRootCmd,
    // Hide commands from MCP
    cobramcp.WithSkipCommands("reconcile", "preview"),

    // Force flags on every invocation (also hides them from parameters)
    cobramcp.WithForcedFlags(map[string]string{
        "output": "json",
        "no-color": "true",
    }),

    // Custom flag filter (return true to skip)
    cobramcp.WithFlagFilter(func(name string) bool {
        return strings.HasPrefix(name, "internal-")
    }),

    // Inject context per invocation
    cobramcp.WithContextFunc(func(ctx context.Context, cmd *cobra.Command) context.Context {
        return context.WithValue(ctx, configKey{}, loadConfig())
    }),
)
```

## How it works

1. Walks the cobra command tree recursively
2. Skips commands without `RunE` and default noise (`help`, `version`, `completion`)
3. Introspects each command's flags to build MCP tool input schemas (`bool` -> boolean, `int` -> number, everything else -> string)
4. On tool invocation, builds a fresh command tree, sets args/flags, captures stdout/stderr, and returns the output

## Defaults

Commands skipped by default: `help`, `version`, `completion`, `mcp`

Flags skipped by default: `help`
