package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A coverage block is written the way a Go cover profile writes it:
// "<import path>/<file>.go:<line>.<col>,<line>.<col>". Two profiles of the same
// source name the same blocks, whether they come from `go test -coverprofile`
// or from `go tool covdata textfmt`.

// perTestCoverage is which blocks each test of one package executes when it
// is run on its own.
type perTestCoverage struct {
	// Package is the import path of the package whose tests were run.
	Package string `json:"package"`
	// CoverPkg is the -coverpkg pattern the blocks were recorded for.
	CoverPkg string `json:"coverpkg"`
	// Statements is the number of statements of every block that any test
	// executed.
	Statements map[string]int `json:"statements"`
	// Tests maps a test function to the blocks it executed, sorted.
	Tests map[string][]string `json:"tests"`
	// Failed lists the tests that did not pass when run on their own. Their
	// blocks are recorded all the same.
	Failed []string `json:"failed,omitempty"`
}

// parseCoverProfile reads a Go cover profile. It returns the number of
// statements of every block in it, and the set of blocks with a count above
// zero. A block that appears more than once is covered if any line says so.
func parseCoverProfile(r io.Reader) (statements map[string]int, covered map[string]bool, err error) {
	statements = map[string]int{}
	covered = map[string]bool{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		// <block> <statements> <count>; the block can hold spaces in a path.
		last := strings.LastIndexByte(line, ' ')
		if last < 0 {
			return nil, nil, fmt.Errorf("line %d: not a cover profile line: %q", n, line)
		}
		mid := strings.LastIndexByte(line[:last], ' ')
		if mid < 0 {
			return nil, nil, fmt.Errorf("line %d: not a cover profile line: %q", n, line)
		}
		block := line[:mid]
		stmts, err1 := strconv.Atoi(line[mid+1 : last])
		count, err2 := strconv.Atoi(line[last+1:])
		if err1 != nil || err2 != nil || !strings.Contains(block, ":") {
			return nil, nil, fmt.Errorf("line %d: not a cover profile line: %q", n, line)
		}
		statements[block] = stmts
		if count > 0 {
			covered[block] = true
		}
	}
	return statements, covered, scanner.Err()
}

func parseCoverProfileFile(path string) (map[string]int, map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	statements, covered, err := parseCoverProfile(f)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return statements, covered, nil
}

// blockFile and blockLines take a block apart for printing.
func blockFile(block string) string {
	return block[:strings.LastIndexByte(block, ':')]
}

// blockLines returns the first and the last line of a block.
func blockLines(block string) (start, end int) {
	span := block[strings.LastIndexByte(block, ':')+1:]
	from, to, _ := strings.Cut(span, ",")
	startText, _, _ := strings.Cut(from, ".")
	endText, _, _ := strings.Cut(to, ".")
	start, _ = strconv.Atoi(startText)
	end, _ = strconv.Atoi(endText)
	return start, end
}

// coverGap is one block that old tests executed and nothing new does.
type coverGap struct {
	Block      string
	Statements int
	// Tests are the old tests that executed the block.
	Tests []string
}

// coverGapReport is the outcome of comparing what the old tests of a package
// executed with what their replacements execute.
type coverGapReport struct {
	// OldBlocks and OldStatements count what the old tests executed, after
	// the file filter.
	OldBlocks, OldStatements int
	// Gaps are the blocks among those that the new profiles do not cover,
	// sorted by file and line.
	Gaps []coverGap
}

func (r coverGapReport) gapStatements() int {
	n := 0
	for _, g := range r.Gaps {
		n += g.Statements
	}
	return n
}

// findCoverGaps lists the blocks that the tests in old executed and that are
// not in newCovered. only, when set, restricts the comparison to files whose
// path matches. tests, when set, restricts it to those old tests: the gaps of
// a subset say what would be lost by deleting just that subset.
func findCoverGaps(old perTestCoverage, newCovered map[string]bool, only *regexp.Regexp, tests map[string]bool) coverGapReport {
	executedBy := map[string][]string{}
	for name, blocks := range old.Tests {
		if tests != nil && !tests[name] {
			continue
		}
		for _, block := range blocks {
			if only != nil && !only.MatchString(blockFile(block)) {
				continue
			}
			executedBy[block] = append(executedBy[block], name)
		}
	}
	var report coverGapReport
	for block, names := range executedBy {
		report.OldBlocks++
		report.OldStatements += old.Statements[block]
		if newCovered[block] {
			continue
		}
		sort.Strings(names)
		report.Gaps = append(report.Gaps, coverGap{Block: block, Statements: old.Statements[block], Tests: names})
	}
	sort.Slice(report.Gaps, func(i, j int) bool {
		a, b := report.Gaps[i], report.Gaps[j]
		if blockFile(a.Block) != blockFile(b.Block) {
			return blockFile(a.Block) < blockFile(b.Block)
		}
		aStart, _ := blockLines(a.Block)
		bStart, _ := blockLines(b.Block)
		if aStart != bStart {
			return aStart < bStart
		}
		return a.Block < b.Block
	})
	return report
}

// runPerTestCoverage builds the test binary of a package with coverage and
// runs every test function on its own.
func runPerTestCoverage(w io.Writer, pkg, coverPkg string, run *regexp.Regexp) (perTestCoverage, error) {
	out, err := exec.Command("go", "list", "-f", "{{.ImportPath}}\t{{.Dir}}", pkg).Output()
	if err != nil {
		return perTestCoverage{}, fmt.Errorf("go list %s: %w", pkg, err)
	}
	importPath, dir, ok := strings.Cut(strings.TrimSpace(string(out)), "\t")
	if !ok {
		return perTestCoverage{}, fmt.Errorf("go list %s: unexpected output %q", pkg, out)
	}
	if coverPkg == "" {
		coverPkg = importPath
	}

	tmp, err := os.MkdirTemp("", "percover")
	if err != nil {
		return perTestCoverage{}, err
	}
	defer os.RemoveAll(tmp)
	binary := filepath.Join(tmp, "pkg.test")
	build := exec.Command("go", "test", "-c", "-cover", "-covermode=set", "-coverpkg="+coverPkg, "-o", binary, pkg)
	if output, err := build.CombinedOutput(); err != nil {
		return perTestCoverage{}, fmt.Errorf("building the tests of %s: %w\n%s", pkg, err, output)
	}

	list := exec.Command(binary, "-test.list", "^Test")
	list.Dir = dir
	listed, err := list.Output()
	if err != nil {
		return perTestCoverage{}, fmt.Errorf("listing the tests of %s: %w", pkg, err)
	}
	result := perTestCoverage{Package: importPath, CoverPkg: coverPkg, Statements: map[string]int{}, Tests: map[string][]string{}}
	for i, name := range strings.Fields(string(listed)) {
		if !strings.HasPrefix(name, "Test") || (run != nil && !run.MatchString(name)) {
			continue
		}
		profile := filepath.Join(tmp, fmt.Sprintf("%d.out", i))
		cmd := exec.Command(binary, "-test.run", "^"+regexp.QuoteMeta(name)+"$", "-test.count", "1", "-test.coverprofile", profile)
		// Tests read their test data relative to the package directory.
		cmd.Dir = dir
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Run(); err != nil {
			result.Failed = append(result.Failed, name)
			fmt.Fprintf(w, "FAILED on its own: %s (%v)\n", name, err)
		}
		statements, covered, err := parseCoverProfileFile(profile)
		if err != nil {
			return perTestCoverage{}, fmt.Errorf("%s: %w", name, err)
		}
		blocks := make([]string, 0, len(covered))
		for block := range covered {
			blocks = append(blocks, block)
			result.Statements[block] = statements[block]
		}
		sort.Strings(blocks)
		result.Tests[name] = blocks
	}
	sort.Strings(result.Failed)
	return result, nil
}

func cmdPerCover(w io.Writer, args []string) (bool, error) {
	fs := flag.NewFlagSet("percover", flag.ExitOnError)
	pkg := fs.String("pkg", "", "package whose tests to run, for example ./experiments (required)")
	coverPkg := fs.String("coverpkg", "", "-coverpkg pattern to record blocks for (default: the package itself)")
	outFile := fs.String("out", "", "JSON file to write (required)")
	runExpr := fs.String("run", "", "regular expression; only run tests whose name matches")
	_ = fs.Parse(args)
	if *pkg == "" || *outFile == "" {
		return false, fmt.Errorf("-pkg and -out are required")
	}
	run, err := compileOnly(*runExpr)
	if err != nil {
		return false, err
	}
	result, err := runPerTestCoverage(w, *pkg, *coverPkg, run)
	if err != nil {
		return false, err
	}
	data, err := json.MarshalIndent(result, "", " ")
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(*outFile, data, 0o644); err != nil {
		return false, err
	}
	statements := 0
	for _, n := range result.Statements {
		statements += n
	}
	fmt.Fprintf(w, "%s: %d tests run one by one; together they execute %d blocks (%d statements) of %s; %d did not pass on their own\n",
		result.Package, len(result.Tests), len(result.Statements), statements, result.CoverPkg, len(result.Failed))
	return len(result.Failed) == 0, nil
}

func cmdCoverGap(w io.Writer, args []string) (bool, error) {
	fs := flag.NewFlagSet("covergap", flag.ExitOnError)
	oldFile := fs.String("old", "", "JSON file written by percover for the old tests (required)")
	var newFiles dirList
	fs.Var(&newFiles, "new", "cover profile of what replaces the old tests; repeatable (required)")
	onlyExpr := fs.String("only", "", "regular expression; only compare files whose path matches")
	testsExpr := fs.String("tests", "", "regular expression; only take the old tests whose name matches")
	maxTests := fs.Int("names", 3, "how many old test names to print per block")
	_ = fs.Parse(args)
	if *oldFile == "" || len(newFiles) == 0 {
		return false, fmt.Errorf("-old and -new are required")
	}
	only, err := compileOnly(*onlyExpr)
	if err != nil {
		return false, err
	}
	testsRe, err := compileOnly(*testsExpr)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(*oldFile)
	if err != nil {
		return false, err
	}
	var old perTestCoverage
	if err := json.Unmarshal(data, &old); err != nil {
		return false, fmt.Errorf("%s: %w", *oldFile, err)
	}
	var tests map[string]bool
	if testsRe != nil {
		tests = map[string]bool{}
		for name := range old.Tests {
			if testsRe.MatchString(name) {
				tests[name] = true
			}
		}
	}
	newCovered := map[string]bool{}
	for _, file := range newFiles {
		_, covered, err := parseCoverProfileFile(file)
		if err != nil {
			return false, err
		}
		for block := range covered {
			newCovered[block] = true
		}
	}

	report := findCoverGaps(old, newCovered, only, tests)
	file := ""
	for _, gap := range report.Gaps {
		if f := blockFile(gap.Block); f != file {
			file = f
			fmt.Fprintf(w, "%s\n", strings.TrimPrefix(file, "github.com/argoproj/argo-rollouts/"))
		}
		start, end := blockLines(gap.Block)
		names := gap.Tests
		more := ""
		if len(names) > *maxTests {
			more = fmt.Sprintf(" and %d more", len(names)-*maxTests)
			names = names[:*maxTests]
		}
		lines := strconv.Itoa(start)
		if end != start {
			lines += "-" + strconv.Itoa(end)
		}
		fmt.Fprintf(w, "  %-9s %d stmt  %s%s\n", lines, gap.Statements, strings.Join(names, ", "), more)
	}
	fmt.Fprintf(w, "the old tests execute %d blocks (%d statements); %d blocks (%d statements) of those are executed by none of the new profiles\n",
		report.OldBlocks, report.OldStatements, len(report.Gaps), report.gapStatements())
	// Coverage on a real cluster varies from run to run: this is a list to
	// read, not a gate.
	return true, nil
}
