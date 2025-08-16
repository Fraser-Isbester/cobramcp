package cobramcp_test

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Fraser-Isbester/cobramcp"
)

// newDemoCLI builds a sample CLI with get/items, get/widgets, lint, and version.
func newDemoCLI() *cobra.Command {
	root := &cobra.Command{Use: "mycli"}

	get := &cobra.Command{Use: "get", Short: "Get resources"}
	get.AddCommand(&cobra.Command{
		Use:   "items",
		Short: "List items",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), `{"items":["a","b"]}`)
			return nil
		},
	})

	widgets := &cobra.Command{
		Use:   "widgets",
		Short: "List widgets",
		RunE: func(cmd *cobra.Command, args []string) error {
			team, _ := cmd.Flags().GetString("team")
			output, _ := cmd.Flags().GetString("output")
			fmt.Fprintf(cmd.OutOrStdout(), `{"team":%q,"format":%q}`+"\n", team, output)
			return nil
		},
	}
	widgets.Flags().String("team", "", "filter by team")
	widgets.Flags().String("output", "table", "output format")
	get.AddCommand(widgets)

	root.AddCommand(get)
	root.AddCommand(&cobra.Command{
		Use:   "lint",
		Short: "Lint config",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), "ok")
			return nil
		},
	})
	root.AddCommand(&cobra.Command{
		Use:  "version",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	})

	return root
}

// ExampleCommand shows the simplest integration: add an "mcp" subcommand to
// an existing cobra CLI. The MCP server will auto-generate tools for every
// leaf command with RunE.
func ExampleCommand() {
	root := newDemoCLI()

	// One line to add MCP support. "version" is skipped by default.
	root.AddCommand(cobramcp.Command("mycli", "1.0.0", newDemoCLI))

	// Verify the mcp subcommand was added.
	for _, c := range root.Commands() {
		if c.Use == "mcp" {
			fmt.Println("mcp command registered")
		}
	}
	// Output:
	// mcp command registered
}

// ExampleNew_withOptions shows configuring the bridge with multiple options:
// skipping commands, forcing flags, and filtering flags.
func ExampleNew_withOptions() {
	s := cobramcp.New("mycli", "1.0.0", newDemoCLI,
		cobramcp.WithSkipCommands("lint"),
		cobramcp.WithForcedFlags(map[string]string{
			"output": "json",
		}),
	)
	fmt.Printf("server created: %T\n", s)
	// Output:
	// server created: *cobramcp.Server
}

// ExampleNew_withContextFunc shows injecting per-invocation context, useful
// for pre-loading resources (e.g. schema data) that commands can retrieve.
func ExampleNew_withContextFunc() {
	type configKey struct{}

	builder := func() *cobra.Command {
		root := &cobra.Command{Use: "app"}
		root.AddCommand(&cobra.Command{
			Use:   "status",
			Short: "Show status",
			RunE: func(cmd *cobra.Command, args []string) error {
				cfg := cmd.Context().Value(configKey{}).(string)
				fmt.Fprintf(cmd.OutOrStdout(), "config=%s\n", cfg)
				return nil
			},
		})
		return root
	}

	s := cobramcp.New("app", "2.0.0", builder,
		cobramcp.WithContextFunc(func(ctx context.Context, _ *cobra.Command) context.Context {
			return context.WithValue(ctx, configKey{}, "production")
		}),
	)
	fmt.Printf("server with context func: %T\n", s)
	// Output:
	// server with context func: *cobramcp.Server
}

// ExampleWithForcedFlags shows how forced flags work: they're applied to
// every command invocation and hidden from MCP tool parameters.
func ExampleWithForcedFlags() {
	s := cobramcp.New("mycli", "1.0.0", newDemoCLI,
		cobramcp.WithForcedFlags(map[string]string{
			"output":     "json",
			"no-headers": "true",
		}),
	)
	fmt.Printf("server with forced flags: %T\n", s)
	// Output:
	// server with forced flags: *cobramcp.Server
}

// ExampleWithFlagFilter shows filtering out flags by name pattern, useful
// when a CLI has many internal flags that shouldn't be exposed to LLMs.
func ExampleWithFlagFilter() {
	s := cobramcp.New("mycli", "1.0.0", newDemoCLI,
		cobramcp.WithFlagFilter(func(name string) bool {
			// Hide all "schema-*" flags from MCP.
			return len(name) > 7 && name[:7] == "schema-"
		}),
	)
	fmt.Printf("server with flag filter: %T\n", s)
	// Output:
	// server with flag filter: *cobramcp.Server
}
