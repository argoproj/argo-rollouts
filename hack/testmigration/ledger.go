package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// The ledger says, for every unit test of a package that is being moved off
// the fake clientset, what becomes of it. It is a YAML file:
//
//	experiments:
//	  TestNameCollision:
//	    scenario: test/e2e:TestExperimentReplicaSetNameCollision
//	  TestRemoveInvalidSpec:
//	    unit: experiments:TestInvalidSpecCondition
//	  TestSomething:
//	    covered: test/e2e:TestExperimentWithService
//	  TestOther:
//	    dropped: asserts only the order of two API calls
//	  TestBoth:
//	    unit: experiments:TestPhaseTable
//	    scenario: test/e2e:TestExperimentFailedAnalysis
//	    note: free text
//
// The first key is the directory of the package, the second the name of a
// test function in it.

// ledgerRow is what becomes of one test: either it is dropped, or one or more
// of scenario, unit and covered say which tests assert what it asserted. A
// test whose logic went to a unit test and whose wiring went to a scenario
// has both.
type ledgerRow struct {
	// Scenario names the real-cluster tests that assert what the test
	// asserted, as "<dir>:<TestName>", separated by commas.
	Scenario string `json:"scenario,omitempty"`
	// Unit names the unit tests without a fake clientset that assert it. A
	// test that names itself is kept as it is.
	Unit string `json:"unit,omitempty"`
	// Covered names tests that existed before and already assert it.
	Covered string `json:"covered,omitempty"`
	// Dropped is the reason nothing asserts it any more.
	Dropped string `json:"dropped,omitempty"`
	// Note is free text.
	Note string `json:"note,omitempty"`
}

// targets returns the tests a row refers to.
func (r ledgerRow) targets() []string {
	var out []string
	for _, field := range []string{r.Scenario, r.Unit, r.Covered} {
		for _, target := range strings.Split(field, ",") {
			if target = strings.TrimSpace(target); target != "" {
				out = append(out, target)
			}
		}
	}
	return out
}

// dispositions returns which of the four fields are set.
func (r ledgerRow) dispositions() []string {
	var set []string
	for name, value := range map[string]string{"scenario": r.Scenario, "unit": r.Unit, "covered": r.Covered, "dropped": r.Dropped} {
		if strings.TrimSpace(value) != "" {
			set = append(set, name)
		}
	}
	sort.Strings(set)
	return set
}

type ledger map[string]map[string]ledgerRow

func loadLedger(path string) (ledger, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l ledger
	if err := yaml.UnmarshalStrict(data, &l); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return l, nil
}

// ledgerReport is the outcome of checking a ledger.
type ledgerReport struct {
	// Problems make the check fail.
	Problems []string
	// Pending are tests that have a row which replaces or drops them and
	// that still exist: the deletion has not happened yet.
	Pending []string
	// Counts is the number of rows per disposition.
	Counts map[string]int
}

func (r ledgerReport) ok() bool { return len(r.Problems) == 0 }

// checkLedger checks the rows of one package directory.
//
// base and head are the names of the test functions in that directory at the
// baseline and now. exists reports whether "<dir>:<TestName>" is a test now,
// in any directory.
func checkLedger(dir string, rows map[string]ledgerRow, base, head map[string]bool, exists func(target string) bool) ledgerReport {
	report := ledgerReport{Counts: map[string]int{}}
	problem := func(format string, args ...any) {
		report.Problems = append(report.Problems, fmt.Sprintf(format, args...))
	}

	// What the rows of this package point at within the package: such a test
	// is the replacement of another and needs no row of its own.
	isTarget := map[string]bool{}
	for _, row := range rows {
		for _, target := range row.targets() {
			if targetDir, name, ok := strings.Cut(target, ":"); ok && targetDir == dir {
				isTarget[name] = true
			}
		}
	}

	for name := range base {
		if _, ok := rows[name]; !ok {
			problem("%s:%s was a test at the baseline and has no row", dir, name)
		}
	}
	for name := range head {
		if _, ok := rows[name]; !ok && !base[name] && !isTarget[name] {
			problem("%s:%s is a test now, has no row, and no row names it as a replacement", dir, name)
		}
	}

	for name, row := range rows {
		id := dir + ":" + name
		if !base[name] && !head[name] {
			problem("%s has a row but is a test neither at the baseline nor now", id)
			continue
		}
		set := row.dispositions()
		dropped := strings.TrimSpace(row.Dropped) != ""
		switch {
		case len(set) == 0:
			problem("%s: a row says what became of the test, with scenario, unit, covered or dropped; this one has none of them", id)
			continue
		case dropped && len(set) > 1:
			problem("%s: a test is either dropped or replaced; this row has %s", id, strings.Join(set, ", "))
			continue
		}
		for _, disposition := range set {
			report.Counts[disposition]++
		}
		keptAsIs := false
		for _, target := range row.targets() {
			if !strings.Contains(target, ":") {
				problem("%s: %q is not of the form <dir>:<TestName>", id, target)
				continue
			}
			if !exists(target) {
				problem("%s: %s does not exist", id, target)
			}
			if target == id {
				keptAsIs = true
			}
		}
		if keptAsIs && !strings.Contains(row.Unit, id) {
			problem("%s: only a unit row can name the test itself", id)
		}
		if head[name] && !keptAsIs {
			report.Pending = append(report.Pending, id)
		}
	}
	sort.Strings(report.Problems)
	sort.Strings(report.Pending)
	return report
}

func cmdLedgerCheck(w io.Writer, args []string) (bool, error) {
	fs := flag.NewFlagSet("ledger-check", flag.ExitOnError)
	base := fs.String("base", "", "git ref of the baseline (required)")
	file := fs.String("ledger", "test/migration-ledger.yaml", "the ledger")
	_ = fs.Parse(args)
	if *base == "" {
		return false, fmt.Errorf("-base is required")
	}
	l, err := loadLedger(*file)
	if err != nil {
		return false, err
	}

	// Every test that exists now, in the ledger's packages and in whatever
	// directories the rows point at.
	dirs := map[string]bool{}
	for dir, rows := range l {
		dirs[dir] = true
		for _, row := range rows {
			for _, target := range row.targets() {
				if targetDir, _, ok := strings.Cut(target, ":"); ok {
					dirs[targetDir] = true
				}
			}
		}
	}
	names := func(ref string, dir string) (map[string]bool, error) {
		files, err := loadTestFiles(ref, []string{dir})
		if err != nil {
			return nil, err
		}
		inv, err := buildInventory(files)
		if err != nil {
			return nil, err
		}
		out := map[string]bool{}
		for _, t := range inv.Tests {
			// Only the tests of the directory itself, not of directories below it.
			if t.Dir == dir {
				out[t.name()] = true
			}
		}
		return out, nil
	}
	now := map[string]map[string]bool{}
	for dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			now[dir] = map[string]bool{}
			continue
		}
		if now[dir], err = names("", dir); err != nil {
			return false, err
		}
	}
	exists := func(target string) bool {
		dir, name, _ := strings.Cut(target, ":")
		return now[dir][name]
	}

	ok := true
	packages := make([]string, 0, len(l))
	for dir := range l {
		packages = append(packages, dir)
	}
	sort.Strings(packages)
	for _, dir := range packages {
		baseNames, err := names(*base, dir)
		if err != nil {
			return false, err
		}
		report := checkLedger(dir, l[dir], baseNames, now[dir], exists)
		for _, p := range report.Problems {
			fmt.Fprintf(w, "PROBLEM  %s\n", p)
		}
		fmt.Fprintf(w, "%s: %d tests at the baseline, %d rows: %d name a scenario, %d a unit test, %d a test that was there before, %d dropped; %d of the tests with a row are still to be deleted\n",
			dir, len(baseNames), len(l[dir]), report.Counts["scenario"], report.Counts["unit"], report.Counts["covered"], report.Counts["dropped"], len(report.Pending))
		ok = ok && report.ok()
	}
	return ok, nil
}
