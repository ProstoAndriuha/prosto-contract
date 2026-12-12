// Package cli implements the Cobra command-line interface for ProstoContract.
package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/ProstoAndriuha/prosto-contract/adapters"
	"github.com/ProstoAndriuha/prosto-contract/pkg/contract"
	"github.com/ProstoAndriuha/prosto-contract/pkg/diff"
	"github.com/ProstoAndriuha/prosto-contract/pkg/policy"
	"github.com/ProstoAndriuha/prosto-contract/pkg/report"
	"github.com/ProstoAndriuha/prosto-contract/pkg/rules"
	"github.com/spf13/cobra"
)

// BuildInfo carries release metadata injected via ldflags.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// ExitError signals a specific process exit code without calling os.Exit directly.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

func (e *ExitError) Unwrap() error { return e.Err }

// Execute runs the CLI with the provided arguments and returns the exit code.
func Execute(args []string, stdout, stderr io.Writer, info BuildInfo) int {
	if info.Version == "" {
		info.Version = "0.1.1"
	}
	if info.Commit == "" {
		info.Commit = "dev"
	}
	if info.Date == "" {
		info.Date = "unknown"
	}

	root := NewRootCommand(stdout, stderr, info)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := root.Execute()
	if err == nil {
		return 0
	}

	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		if exitErr.Err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", exitErr.Err)
		}
		return exitErr.Code
	}

	fmt.Fprintf(stderr, "Error: %v\n", err)
	return 2
}

// NewRootCommand constructs the root Cobra command tree.
func NewRootCommand(stdout, stderr io.Writer, info BuildInfo) *cobra.Command {
	reg := adapters.DefaultRegistry()

	root := &cobra.Command{
		Use:           "prosto-contract",
		Short:         "Check data contracts, schemas, and configs for breaking changes",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(
		newCheckCmd(reg, stdout, info),
		newAdaptersCmd(reg, stdout),
		newRulesCmd(stdout),
		newVersionCmd(stdout, info),
	)
	return root
}

type checkOptions struct {
	adapterName string
	format      string
	policyPath  string
	mode        string
	failOn      string
	maxBytes    int64
	maxDepth    int
	outputPath  string
	quiet       bool
}

func newCheckCmd(reg *contract.Registry, stdout io.Writer, info BuildInfo) *cobra.Command {
	opts := checkOptions{
		adapterName: "auto",
		format:      "text",
		maxBytes:    contract.DefaultLimits().MaxBytes,
		maxDepth:    contract.DefaultLimits().MaxDepth,
	}

	cmd := &cobra.Command{
		Use:   "check <old> <new>",
		Short: "Compare two contracts or schemas for compatibility",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCheck(args[0], args[1], opts, reg, stdout, info)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&opts.adapterName, "adapter", "a", opts.adapterName, "Contract adapter (auto, env, json, jsonschema, yaml)")
	f.StringVarP(&opts.format, "format", "f", opts.format, "Output format (text, json, markdown, sarif)")
	f.StringVarP(&opts.policyPath, "policy", "p", "", "Path to YAML policy configuration file")
	f.StringVar(&opts.mode, "mode", "", "Compatibility mode override (backward, strict, lenient)")
	f.StringVar(&opts.failOn, "fail-on", "", "Minimum severity to fail on (error, warning)")
	f.Int64Var(&opts.maxBytes, "max-bytes", opts.maxBytes, "Maximum input file size in bytes")
	f.IntVar(&opts.maxDepth, "max-depth", opts.maxDepth, "Maximum input nesting depth")
	f.StringVarP(&opts.outputPath, "output", "o", "", "Write report to file instead of stdout")
	f.BoolVarP(&opts.quiet, "quiet", "q", false, "Hide info-level findings in text reports")

	return cmd
}

func runCheck(oldPath, newPath string, opts checkOptions, reg *contract.Registry, stdout io.Writer, info BuildInfo) error {
	pol := policy.Default()
	if opts.policyPath != "" {
		loaded, err := policy.Load(opts.policyPath)
		if err != nil {
			return &ExitError{Code: 2, Err: err}
		}
		pol = loaded
	}
	if opts.mode != "" {
		pol.Mode = policy.Mode(strings.ToLower(strings.TrimSpace(opts.mode)))
	}
	if opts.failOn != "" {
		pol.FailOn = strings.ToLower(strings.TrimSpace(opts.failOn))
	}
	if err := pol.Validate(); err != nil {
		return &ExitError{Code: 2, Err: err}
	}

	rep, err := report.NewReporter(opts.format)
	if err != nil {
		return &ExitError{Code: 2, Err: err}
	}

	limits := contract.NormalizeLimits(contract.ParseLimits{
		MaxBytes: opts.maxBytes,
		MaxDepth: opts.maxDepth,
		MaxNodes: contract.DefaultLimits().MaxNodes,
	})

	oldDoc, oldAdapterName, err := loadContract(oldPath, opts.adapterName, reg, limits)
	if err != nil {
		return &ExitError{Code: 2, Err: err}
	}
	newDoc, newAdapterName, err := loadContract(newPath, opts.adapterName, reg, limits)
	if err != nil {
		return &ExitError{Code: 2, Err: err}
	}

	changes, err := diff.Compare(oldDoc, newDoc)
	if err != nil {
		return &ExitError{Code: 2, Err: err}
	}

	adapterLabel := oldAdapterName
	if oldAdapterName != newAdapterName {
		adapterLabel = oldAdapterName + "→" + newAdapterName
	}

	findings := rules.Evaluate(changes, pol)
	res := report.BuildResult(info.Version, oldPath, newPath, adapterLabel, oldDoc.Kind, findings, pol)

	// Keep the original result for the policy decision and structured reports.
	presented := res
	if opts.quiet && rep.Name() == "text" {
		presented.Findings = slices.DeleteFunc(slices.Clone(res.Findings), func(f rules.Finding) bool {
			return f.Severity == rules.SeverityInfo
		})
	}

	var out bytes.Buffer
	if err := rep.Render(&out, presented); err != nil {
		return &ExitError{Code: 2, Err: fmt.Errorf("render %s report: %w", rep.Name(), err)}
	}

	if opts.outputPath != "" {
		if err := os.WriteFile(opts.outputPath, out.Bytes(), 0o600); err != nil {
			return &ExitError{Code: 2, Err: fmt.Errorf("write output %q: %w", opts.outputPath, err)}
		}
	} else {
		if _, err := stdout.Write(out.Bytes()); err != nil {
			return &ExitError{Code: 2, Err: fmt.Errorf("write stdout: %w", err)}
		}
	}

	if res.ExitCode != 0 {
		return &ExitError{Code: res.ExitCode}
	}
	return nil
}

func loadContract(filePath, adapterName string, reg *contract.Registry, limits contract.ParseLimits) (*contract.Document, string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, "", fmt.Errorf("open %q: %w", filePath, err)
	}
	defer f.Close()

	data, err := contract.ReadLimited(f, limits.MaxBytes)
	if err != nil {
		return nil, "", fmt.Errorf("%q: %w", filePath, err)
	}

	var adapter contract.Adapter
	if adapterName == "" || strings.EqualFold(adapterName, "auto") {
		adapter, err = reg.Detect(filePath, data)
		if err != nil {
			return nil, "", err
		}
	} else {
		var ok bool
		adapter, ok = reg.Get(adapterName)
		if !ok {
			return nil, "", fmt.Errorf("unknown adapter %q", adapterName)
		}
	}

	doc, err := adapter.Parse(bytes.NewReader(data), limits)
	if err != nil {
		return nil, "", fmt.Errorf("%q (%s): %w", filePath, adapter.Name(), err)
	}
	return doc, adapter.Name(), nil
}

func newAdaptersCmd(reg *contract.Registry, stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "adapters",
		Short: "List registered contract adapters",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tEXTENSIONS")
			for _, a := range reg.List() {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", a.Name(), a.Kind(), strings.Join(a.Extensions(), ", "))
			}
			return tw.Flush()
		},
	}
}

func newRulesCmd(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "rules",
		Short: "List built-in compatibility rules",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tSEVERITY\tDESCRIPTION")
			for _, r := range rules.Catalog() {
				fmt.Fprintf(tw, "%s\t%s\t%s\n", r.ID, r.DefaultSeverity, r.Description)
			}
			return tw.Flush()
		},
	}
}

func newVersionCmd(stdout io.Writer, info BuildInfo) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print ProstoContract version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintf(stdout, "prosto-contract v%s (commit: %s, date: %s)\n", info.Version, info.Commit, info.Date)
			return err
		},
	}
}
