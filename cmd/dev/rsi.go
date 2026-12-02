package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"my-bilibili/internal/rsi"
	"my-bilibili/internal/runlog"
)

func metricsCommand(store *runlog.Store, args []string, out, errOut io.Writer) error {
	flags := newFlags("metrics", errOut)
	specFilter := flags.String("spec", "", "filter by spec ID")
	if err := parse(flags, args); err != nil {
		return err
	}
	report, err := rsi.CollectMetrics(store, *specFilter)
	if err != nil {
		return err
	}
	return printJSON(out, report)
}

func reflectCommand(store *runlog.Store, args []string, out, errOut io.Writer) error {
	flags := newFlags("reflect", errOut)
	specFilter := flags.String("spec", "", "filter by spec ID")
	minOccurrences := flags.Int("min-occurrences", 2, "minimum recurrence count (must be positive)")
	crossRunOnly := flags.Bool("cross-run-only", false, "require recurrence across distinct runs")
	outPath := flags.String("out", "", "atomically write report JSON to this regular file")
	if err := parse(flags, args); err != nil {
		return err
	}
	if *minOccurrences <= 0 {
		return errors.New("--min-occurrences must be positive")
	}
	if *outPath != "" {
		if err := validateRSIOutput(*outPath); err != nil {
			return err
		}
	}
	report, err := rsi.CollectReflection(store, rsi.ReflectOptions{
		SpecFilter: *specFilter, MinOccurrences: *minOccurrences, CrossRunOnly: *crossRunOnly,
	})
	if err != nil {
		return err
	}
	if *outPath != "" {
		return writeRSIJSON(*outPath, report)
	}
	return printJSON(out, report)
}

func evalCommand(ctx context.Context, root string, args []string, out, errOut io.Writer) error {
	flags := newFlags("eval", errOut)
	suitePath := flags.String("suite", rsi.DefaultEvalSuitePath, "repository-relative offline eval suite")
	outPath := flags.String("out", "", "atomically write candidate report JSON to this regular file")
	comparePath := flags.String("compare", "", "validated baseline report JSON")
	baseRev := flags.String("base", "", "Git revision matching the baseline source commit (requires --compare)")
	if err := parse(flags, args); err != nil {
		return err
	}
	if *comparePath == "" && *baseRev != "" {
		return errors.New("--base requires --compare")
	}
	if *outPath != "" {
		if err := validateRSIOutput(*outPath); err != nil {
			return err
		}
	}
	// Load before evaluating or writing: --compare and --out may be the same file.
	var baseline rsi.EvalReport
	if *comparePath != "" {
		var err error
		baseline, err = rsi.LoadEvalReport(*comparePath)
		if err != nil {
			return fmt.Errorf("load baseline: %w", err)
		}
	}
	var resolvedBase string
	if *baseRev != "" {
		if err := validateGitRevisionArg("base", *baseRev); err != nil {
			return err
		}
		var err error
		resolvedBase, err = orchestrateResolveCommit(ctx, root, *baseRev)
		if err != nil {
			return err
		}
		// LoadEvalReport already validates SHA syntax; its only non-SHA source is unborn.
		if baseline.SourceCommit == "unborn" || !strings.EqualFold(resolvedBase, baseline.SourceCommit) {
			return errors.New("--base must match the baseline source commit (a valid commit SHA)")
		}
	}
	source, err := sourceInfo(root)
	if err != nil {
		return err
	}
	report, err := rsi.RunEvalSuite(ctx, root, *suitePath, source)
	if err != nil {
		return err
	}
	// Capture source changes before report output can add or modify repository files.
	var changedPaths []string
	if *comparePath != "" && *baseRev != "" {
		_, _, changedPaths, err = collectChangedPaths(ctx, root, resolvedBase, "")
		if err != nil {
			return err
		}
	}
	if *outPath != "" {
		if err := writeRSIJSON(*outPath, report); err != nil {
			return err
		}
	}
	if *comparePath == "" {
		if err := printJSON(out, report); err != nil {
			return err
		}
		if !report.AllRequiredPassed {
			return errors.New("eval failed required cases")
		}
		return nil
	}
	cmp, err := rsi.CompareEvalReports(baseline, report, changedPaths)
	if err != nil {
		return err
	}
	if err := printJSON(out, cmp); err != nil {
		return err
	}
	if cmp.Decision == rsi.DecisionRejectRegression || cmp.Decision == rsi.DecisionRejectDirty {
		return fmt.Errorf("eval comparison: %s", cmp.Decision)
	}
	return nil
}

func validateRSIOutput(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat RSI output: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("RSI output must be a regular file, without symlinks")
	}
	return nil
}

func writeRSIJSON(path string, value any) error {
	if err := validateRSIOutput(path); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".rsi-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := printJSON(file, value); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Sync(); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return err
	}
	// Recheck after evaluation and persistence, immediately before replacing the target.
	if err := validateRSIOutput(path); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
