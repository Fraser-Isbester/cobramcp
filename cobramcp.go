package cobramcp

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// defaultSkipCommands are commands universally excluded from MCP tool generation.
var defaultSkipCommands = map[string]bool{
	"mcp":        true,
	"version":    true,
	"completion": true,
	"help":       true,
}

// defaultSkipFlags are flags universally excluded from MCP tool parameters.
var defaultSkipFlags = map[string]bool{
	"help": true,
}

// serverConfig holds the resolved configuration for a Server.
type serverConfig struct {
	skipCommands map[string]bool
	skipFlags    map[string]bool
	flagFilter   func(string) bool
	contextFunc  func(context.Context, *cobra.Command) context.Context
	forcedFlags  map[string]string
}

// Option configures a Server.
type Option func(*serverConfig)

// WithSkipCommands adds command names to exclude from MCP tool generation.
// These are merged with the defaults (mcp, version, completion, help).
func WithSkipCommands(names ...string) Option {
	return func(c *serverConfig) {
		for _, n := range names {
			c.skipCommands[n] = true
		}
	}
}

// WithSkipFlags adds flag names to exclude from all MCP tool parameters.
// These are merged with the default (help).
func WithSkipFlags(names ...string) Option {
	return func(c *serverConfig) {
		for _, n := range names {
			c.skipFlags[n] = true
		}
	}
}

// WithFlagFilter sets a custom flag filter function. Return true to skip the flag.
func WithFlagFilter(fn func(string) bool) Option {
	return func(c *serverConfig) {
		c.flagFilter = fn
	}
}

// WithContextFunc sets a function that injects context per command invocation.
// Useful for injecting pre-loaded resources or configuration.
func WithContextFunc(fn func(context.Context, *cobra.Command) context.Context) Option {
	return func(c *serverConfig) {
		c.contextFunc = fn
	}
}

// WithForcedFlags sets flags to force on every invocation (e.g. {"output": "json"}).
// Forced flags are also excluded from MCP tool parameters automatically.
func WithForcedFlags(flags map[string]string) Option {
	return func(c *serverConfig) {
		for k, v := range flags {
			c.forcedFlags[k] = v
		}
	}
}

// Server wraps an MCP server built from a cobra command tree.
type Server struct {
	name    string
	version string
	builder func() *cobra.Command
	cfg     serverConfig
}

// New creates an MCP server from a cobra command builder.
func New(name, version string, builder func() *cobra.Command, opts ...Option) *Server {
	cfg := serverConfig{
		skipCommands: make(map[string]bool),
		skipFlags:    make(map[string]bool),
		forcedFlags:  make(map[string]string),
	}
	// Apply defaults.
	for k, v := range defaultSkipCommands {
		cfg.skipCommands[k] = v
	}
	for k, v := range defaultSkipFlags {
		cfg.skipFlags[k] = v
	}
	// Apply caller options.
	for _, o := range opts {
		o(&cfg)
	}
	return &Server{
		name:    name,
		version: version,
		builder: builder,
		cfg:     cfg,
	}
}

// Serve starts the MCP server on stdio (blocking).
func (s *Server) Serve() error {
	mcpServer := server.NewMCPServer(s.name, s.version)
	rootCmd := s.builder()
	s.registerTools(mcpServer, rootCmd)
	return server.ServeStdio(mcpServer)
}

// Command returns a cobra.Command that starts the MCP server.
// Drop-in for cmd.AddCommand(cobramcp.Command(...)).
func Command(name, version string, builder func() *cobra.Command, opts ...Option) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start an MCP server.",
		Long:  "Starts a stdio MCP server exposing CLI commands as tools.",
		RunE: func(_ *cobra.Command, _ []string) error {
			s := New(name, version, builder, opts...)
			return s.Serve()
		},
	}
}

// registerTools recursively walks the cobra command tree and registers
// an MCP tool for each leaf command (one that has RunE defined).
func (s *Server) registerTools(mcpServer *server.MCPServer, cmd *cobra.Command) {
	for _, child := range cmd.Commands() {
		childName := commandUseName(child)
		if s.cfg.skipCommands[childName] {
			continue
		}
		if child.HasSubCommands() {
			s.registerTools(mcpServer, child)
			continue
		}
		if child.RunE == nil {
			continue
		}
		tool, handler := s.buildTool(child)
		mcpServer.AddTool(tool, handler)
	}
}

// commandUseName returns the first word of cmd.Use (the command name without
// argument placeholders).
func commandUseName(cmd *cobra.Command) string {
	name := cmd.Use
	if i := strings.IndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	return name
}

// commandPath returns the list of Use-names from root to cmd (excluding root).
func commandPath(cmd *cobra.Command) []string {
	var parts []string
	for c := cmd; c != nil && c.HasParent(); c = c.Parent() {
		parts = append([]string{commandUseName(c)}, parts...)
	}
	return parts
}

// buildTool creates an mcp.Tool and its handler from a cobra command by
// introspecting the command's flags and metadata.
func (s *Server) buildTool(cmd *cobra.Command) (mcp.Tool, server.ToolHandlerFunc) {
	name := strings.Join(commandPath(cmd), "_")
	opts := []mcp.ToolOption{mcp.WithDescription(cmd.Short)}

	// Always offer an args parameter for positional arguments.
	opts = append(opts, mcp.WithString("args",
		mcp.Description("Space-separated positional arguments (e.g. resource names)"),
	))

	// Walk flags and create MCP parameters.
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || s.shouldSkipFlag(f.Name) {
			return
		}
		desc := f.Usage
		switch f.Value.Type() {
		case "bool":
			opts = append(opts, mcp.WithBoolean(f.Name, mcp.Description(desc)))
		case "int":
			opts = append(opts, mcp.WithNumber(f.Name, mcp.Description(desc)))
		default: // string, stringArray, etc.
			opts = append(opts, mcp.WithString(f.Name, mcp.Description(desc)))
		}
	})

	tool := mcp.NewTool(name, opts...)
	path := commandPath(cmd)
	handler := s.makeHandler(path)
	return tool, handler
}

// shouldSkipFlag returns true if a flag should not be exposed as an MCP parameter.
func (s *Server) shouldSkipFlag(name string) bool {
	if s.cfg.skipFlags[name] {
		return true
	}
	if _, forced := s.cfg.forcedFlags[name]; forced {
		return true
	}
	if s.cfg.flagFilter != nil && s.cfg.flagFilter(name) {
		return true
	}
	return false
}

// makeHandler returns an MCP tool handler that executes the cobra command
// identified by path, capturing output.
func (s *Server) makeHandler(path []string) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Build a fresh command tree for each invocation so flag state is clean.
		rootCmd := s.builder()

		// Apply context injection if configured.
		if s.cfg.contextFunc != nil {
			ctx = s.cfg.contextFunc(ctx, rootCmd)
		}
		rootCmd.SetContext(ctx)

		// Find the target subcommand by walking the path.
		targetCmd, _, err := rootCmd.Find(path)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("command not found: %s", strings.Join(path, " "))), nil
		}

		// Apply forced flags.
		for flagName, flagVal := range s.forcedFlags() {
			if targetCmd.Flag(flagName) != nil {
				if err := targetCmd.Flags().Set(flagName, flagVal); err != nil {
					return mcp.NewToolResultError(fmt.Sprintf("failed to set forced flag --%s=%s: %v", flagName, flagVal, err)), nil
				}
			}
		}

		// Build the arg list for rootCmd.SetArgs.
		cmdArgs := make([]string, len(path))
		copy(cmdArgs, path)

		// Sort keys for deterministic arg order.
		args := req.GetArguments()
		keys := make([]string, 0, len(args))
		for key := range args {
			if key == "args" {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			val := args[key]
			switch v := val.(type) {
			case bool:
				if v {
					cmdArgs = append(cmdArgs, fmt.Sprintf("--%s", key))
				}
			case float64:
				cmdArgs = append(cmdArgs, fmt.Sprintf("--%s=%d", key, int(v)))
			case string:
				if v != "" {
					if f := targetCmd.Flag(key); f != nil && f.Value.Type() == "stringArray" {
						for _, item := range strings.Split(v, ",") {
							cmdArgs = append(cmdArgs, fmt.Sprintf("--%s=%s", key, strings.TrimSpace(item)))
						}
					} else {
						cmdArgs = append(cmdArgs, fmt.Sprintf("--%s=%s", key, v))
					}
				}
			default:
				return mcp.NewToolResultError(fmt.Sprintf("unsupported argument type for --%s: %T", key, val)), nil
			}
		}

		// Append positional args.
		if argsVal, ok := args["args"]; ok {
			if argsStr, ok := argsVal.(string); ok && argsStr != "" {
				cmdArgs = append(cmdArgs, strings.Fields(argsStr)...)
			}
		}

		// Capture output.
		var outBuf, errBuf bytes.Buffer
		rootCmd.SetOut(&outBuf)
		rootCmd.SetErr(&errBuf)
		rootCmd.SetArgs(cmdArgs)

		rootCmd.SilenceUsage = true
		rootCmd.SilenceErrors = true

		if err := rootCmd.Execute(); err != nil {
			errMsg := err.Error()
			if errBuf.Len() > 0 {
				errMsg = errBuf.String()
			}
			return mcp.NewToolResultError(errMsg), nil
		}

		output := outBuf.String()
		if output == "" {
			output = errBuf.String()
		}
		if output == "" {
			output = "{}"
		}
		return mcp.NewToolResultText(output), nil
	}
}

// forcedFlags returns the forced flags config.
func (s *Server) forcedFlags() map[string]string {
	return s.cfg.forcedFlags
}
