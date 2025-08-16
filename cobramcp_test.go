package cobramcp

import (
	"context"
	"fmt"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/spf13/cobra"
)

// testBuilder returns a minimal cobra command tree for testing.
func testBuilder() *cobra.Command {
	root := &cobra.Command{Use: "testcli"}

	get := &cobra.Command{Use: "get", Short: "Get resources"}
	get.AddCommand(&cobra.Command{
		Use:   "items",
		Short: "List items",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), "items output")
			return nil
		},
	})

	widgets := &cobra.Command{
		Use:   "widgets",
		Short: "List widgets",
		RunE: func(cmd *cobra.Command, args []string) error {
			team, _ := cmd.Flags().GetString("team")
			out := "widgets"
			if team != "" {
				out += " team=" + team
			}
			fmt.Fprintln(cmd.OutOrStdout(), out)
			return nil
		},
	}
	widgets.Flags().String("team", "", "filter by team")
	widgets.Flags().String("output", "table", "output format")
	widgets.Flags().Bool("verbose", false, "verbose output")
	get.AddCommand(widgets)

	root.AddCommand(get)

	root.AddCommand(&cobra.Command{
		Use:   "lint",
		Short: "Lint things",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintln(cmd.OutOrStdout(), "lint ok")
			return nil
		},
	})

	// Commands that should be skipped by default.
	root.AddCommand(&cobra.Command{
		Use:  "version",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	})
	root.AddCommand(&cobra.Command{
		Use:  "completion",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	})
	root.AddCommand(&cobra.Command{
		Use:  "help",
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	})

	return root
}

func TestRegisterTools_DefaultSkips(t *testing.T) {
	s := New("test", "0.0.1", testBuilder)

	root := testBuilder()
	var registeredNames []string
	collectNames(s, root, &registeredNames)

	assertContains(t, registeredNames, "get_items")
	assertContains(t, registeredNames, "get_widgets")
	assertContains(t, registeredNames, "lint")
	assertNotContains(t, registeredNames, "version")
	assertNotContains(t, registeredNames, "completion")
	assertNotContains(t, registeredNames, "help")
}

func TestRegisterTools_CustomSkips(t *testing.T) {
	s := New("test", "0.0.1", testBuilder, WithSkipCommands("lint"))
	root := testBuilder()
	var names []string
	collectNames(s, root, &names)

	assertContains(t, names, "get_items")
	assertNotContains(t, names, "lint")
}

func TestBuildTool_FlagFiltering(t *testing.T) {
	s := New("test", "0.0.1", testBuilder,
		WithSkipFlags("output"),
		WithFlagFilter(func(name string) bool {
			return name == "verbose"
		}),
	)

	root := testBuilder()
	widgetsCmd, _, _ := root.Find([]string{"get", "widgets"})

	tool, _ := s.buildTool(widgetsCmd)

	if tool.Name != "get_widgets" {
		t.Fatalf("expected tool name get_widgets, got %s", tool.Name)
	}

	props := tool.InputSchema.Properties
	if _, ok := props["team"]; !ok {
		t.Error("expected 'team' parameter to be present")
	}
	if _, ok := props["args"]; !ok {
		t.Error("expected 'args' parameter to be present")
	}
	if _, ok := props["output"]; ok {
		t.Error("expected 'output' parameter to be skipped")
	}
	if _, ok := props["verbose"]; ok {
		t.Error("expected 'verbose' parameter to be skipped by flag filter")
	}
	if _, ok := props["help"]; ok {
		t.Error("expected 'help' parameter to be skipped by default")
	}
}

func TestBuildTool_ForcedFlags(t *testing.T) {
	s := New("test", "0.0.1", testBuilder,
		WithForcedFlags(map[string]string{"output": "json"}),
	)

	root := testBuilder()
	widgetsCmd, _, _ := root.Find([]string{"get", "widgets"})

	tool, _ := s.buildTool(widgetsCmd)

	props := tool.InputSchema.Properties
	if _, ok := props["output"]; ok {
		t.Error("forced flag 'output' should not appear as parameter")
	}
	if _, ok := props["team"]; !ok {
		t.Error("non-forced flag 'team' should appear as parameter")
	}
}

func TestMakeHandler_ExecutesCommand(t *testing.T) {
	s := New("test", "0.0.1", testBuilder)

	handler := s.makeHandler([]string{"get", "items"})
	result, err := handler(context.Background(), mcp.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Result should contain the output text.
	content := result.Content
	if len(content) == 0 {
		t.Fatal("expected non-empty content")
	}
	textContent, ok := content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("expected TextContent, got %T", content[0])
	}
	if textContent.Text != "items output\n" {
		t.Errorf("unexpected output: %q", textContent.Text)
	}
}

func TestMakeHandler_WithContextFunc(t *testing.T) {
	type ctxKey struct{}
	var captured string

	builder := func() *cobra.Command {
		root := &cobra.Command{Use: "app"}
		root.AddCommand(&cobra.Command{
			Use:   "check",
			Short: "Check context",
			RunE: func(cmd *cobra.Command, args []string) error {
				val, _ := cmd.Context().Value(ctxKey{}).(string)
				captured = val
				fmt.Fprintln(cmd.OutOrStdout(), "checked")
				return nil
			},
		})
		return root
	}

	s := New("test", "0.0.1", builder,
		WithContextFunc(func(ctx context.Context, _ *cobra.Command) context.Context {
			return context.WithValue(ctx, ctxKey{}, "injected")
		}),
	)

	handler := s.makeHandler([]string{"check"})
	_, err := handler(context.Background(), mcp.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if captured != "injected" {
		t.Errorf("expected context value 'injected', got %q", captured)
	}
}

func TestMakeHandler_ForcedFlags(t *testing.T) {
	builder := func() *cobra.Command {
		root := &cobra.Command{Use: "app"}
		cmd := &cobra.Command{
			Use:   "show",
			Short: "Show something",
			RunE: func(cmd *cobra.Command, args []string) error {
				out, _ := cmd.Flags().GetString("output")
				fmt.Fprintln(cmd.OutOrStdout(), "format="+out)
				return nil
			},
		}
		cmd.Flags().String("output", "table", "output format")
		root.AddCommand(cmd)
		return root
	}

	s := New("test", "0.0.1", builder,
		WithForcedFlags(map[string]string{"output": "json"}),
	)

	handler := s.makeHandler([]string{"show"})
	result, err := handler(context.Background(), mcp.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	textContent := result.Content[0].(mcp.TextContent)
	if textContent.Text != "format=json\n" {
		t.Errorf("expected forced output=json, got %q", textContent.Text)
	}
}

func TestMakeHandler_ErrorReturnsToolError(t *testing.T) {
	builder := func() *cobra.Command {
		root := &cobra.Command{Use: "app"}
		root.AddCommand(&cobra.Command{
			Use:   "fail",
			Short: "Always fails",
			RunE: func(cmd *cobra.Command, args []string) error {
				return fmt.Errorf("something went wrong")
			},
		})
		return root
	}

	s := New("test", "0.0.1", builder)
	handler := s.makeHandler([]string{"fail"})
	result, err := handler(context.Background(), mcp.CallToolRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError to be true")
	}
}

func TestCommandUseName(t *testing.T) {
	tests := []struct {
		use  string
		want string
	}{
		{"preview <app> <template>", "preview"},
		{"lint", "lint"},
		{"get items", "get"},
	}
	for _, tt := range tests {
		cmd := &cobra.Command{Use: tt.use}
		got := commandUseName(cmd)
		if got != tt.want {
			t.Errorf("commandUseName(%q) = %q, want %q", tt.use, got, tt.want)
		}
	}
}

func TestCommandPath(t *testing.T) {
	root := &cobra.Command{Use: "cli"}
	parent := &cobra.Command{Use: "get"}
	child := &cobra.Command{Use: "apps"}
	root.AddCommand(parent)
	parent.AddCommand(child)

	path := commandPath(child)
	if len(path) != 2 || path[0] != "get" || path[1] != "apps" {
		t.Errorf("expected [get apps], got %v", path)
	}

	singlePath := commandPath(parent)
	if len(singlePath) != 1 || singlePath[0] != "get" {
		t.Errorf("expected [get], got %v", singlePath)
	}
}

// --- helpers ---

// collectNames walks the command tree the same way registerTools does and
// collects the tool names that would be registered.
func collectNames(s *Server, cmd *cobra.Command, names *[]string) {
	for _, child := range cmd.Commands() {
		childName := commandUseName(child)
		if s.cfg.skipCommands[childName] {
			continue
		}
		if child.HasSubCommands() {
			collectNames(s, child, names)
			continue
		}
		if child.RunE == nil {
			continue
		}
		tool, _ := s.buildTool(child)
		*names = append(*names, tool.Name)
	}
}

func assertContains(t *testing.T, slice []string, item string) {
	t.Helper()
	for _, s := range slice {
		if s == item {
			return
		}
	}
	t.Errorf("expected %v to contain %q", slice, item)
}

func assertNotContains(t *testing.T, slice []string, item string) {
	t.Helper()
	for _, s := range slice {
		if s == item {
			t.Errorf("expected %v to not contain %q", slice, item)
			return
		}
	}
}
