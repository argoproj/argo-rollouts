package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const baseSrc = `package e2e

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type CanarySuite struct{ suite.Suite }

func TestCanarySuite(t *testing.T) {
	suite.Run(t, new(CanarySuite))
}

func (s *CanarySuite) SetupSuite() {}

func (s *CanarySuite) TestScale() {
	s.Given().
		HealthyRollout("@a.yaml").
		When().
		UpdateSpec()
}

func (s *CanarySuite) TestEphemeralMetadata() {
	s.T().Log("canary")
}

func (s *CanarySuite) helper() {}

type BlueGreenSuite struct{ suite.Suite }

func TestBlueGreenSuite(t *testing.T) {
	suite.Run(t, &BlueGreenSuite{})
}

func (s *BlueGreenSuite) TestEphemeralMetadata() {
	s.T().Log("bluegreen")
}

type NeverRunSuite struct{}

func (s *NeverRunSuite) TestOrphan() {}

func TestPlain(t *testing.T) {
	t.Run("sub one", func(t *testing.T) {})
}

func TestMain(m *testing.M) {}

func Testify() {}
`

func inv(t *testing.T, src string) inventory {
	t.Helper()
	out, err := buildInventory([]sourceFile{{Path: "test/e2e/x_test.go", Src: []byte(src)}})
	require.NoError(t, err)
	return out
}

func names(tests []test) []string {
	var out []string
	for _, t := range tests {
		out = append(out, t.name())
	}
	return out
}

func TestIsTestFuncName(t *testing.T) {
	assert.True(t, isTestFuncName("Test"))
	assert.True(t, isTestFuncName("TestFoo"))
	assert.True(t, isTestFuncName("Test_foo"))
	assert.True(t, isTestFuncName("Test1"))
	assert.False(t, isTestFuncName("Testify"))
	assert.False(t, isTestFuncName("SetupSuite"))
}

func TestBuildInventory(t *testing.T) {
	got := inv(t, baseSrc)

	assert.Equal(t, []string{
		"TestBlueGreenSuite/TestEphemeralMetadata",
		"TestCanarySuite/TestEphemeralMetadata",
		"TestCanarySuite/TestScale",
		"TestPlain",
	}, names(got.Tests))

	require.Len(t, got.Orphans, 1)
	assert.Equal(t, "NeverRunSuite", got.Orphans[0].Suite)
	assert.Equal(t, "TestOrphan", got.Orphans[0].Name)
	assert.Empty(t, got.EmptyRunners)

	scale := got.byName("test/e2e")["TestCanarySuite/TestScale"]
	assert.Equal(t, "s", scale.Receiver)
	assert.Equal(t, "CanarySuite", scale.Suite)
	assert.Equal(t, "TestCanarySuite", scale.Runner)
	assert.Equal(t, "test/e2e:TestCanarySuite/TestScale", scale.id())
	assert.Equal(t, "\ts.Given().\n\t\tHealthyRollout(\"@a.yaml\").\n\t\tWhen().\n\t\tUpdateSpec()", scale.Body)

	assert.Equal(t, []string{"sub one"}, got.byName("")["TestPlain"].Subtests)
}

func TestBuildInventoryEmptyRunner(t *testing.T) {
	got := inv(t, `package e2e

func TestCanarySuite(t *testing.T) { suite.Run(t, new(CanarySuite)) }
`)
	assert.Empty(t, got.Tests)
	assert.Equal(t, []string{"test/e2e:TestCanarySuite"}, got.EmptyRunners)
}

func TestConstructorDetection(t *testing.T) {
	got := inv(t, `package e2e

func TestA(t *testing.T) {
	s := newCanaryTest(t)
	s.Given()
}

func TestB(t *testing.T) {
	s := fixtures.New(t, fixtures.Serial("needs the whole node"))
	s.Given()
}

func TestC(t *testing.T) {
	s := somethingElse(t)
	s.Given()
}

func TestD(t *testing.T) {
	s := newCanaryTest(other)
	s.Given()
}
`)
	byName := got.byName("")
	assert.Equal(t, "s", byName["TestA"].CtorVar)
	assert.Equal(t, "\ts.Given()", byName["TestA"].Rest)
	assert.Equal(t, "s", byName["TestB"].CtorVar)
	assert.Empty(t, byName["TestC"].CtorVar)
	assert.Empty(t, byName["TestD"].CtorVar)
}

const convertedSrc = `package e2e

import "testing"

func newCanaryTest(t *testing.T) *fixtures.Test { return fixtures.New(t) }

func TestScale(t *testing.T) {
	s := newCanaryTest(t)
	s.Given().
		HealthyRollout("@a.yaml").
		When().
		UpdateSpec()
}

func TestCanaryEphemeralMetadata(t *testing.T) {
	s := newCanaryTest(t)
	s.T().Log("canary")
}

type BlueGreenSuite struct{ suite.Suite }

func TestBlueGreenSuite(t *testing.T) {
	suite.Run(t, &BlueGreenSuite{})
}

func (s *BlueGreenSuite) TestEphemeralMetadata() {
	s.T().Log("bluegreen")
}

func TestPlain(t *testing.T) {
	t.Run("sub one", func(t *testing.T) {})
}
`

var canaryRename = map[string]string{"TestCanarySuite/TestEphemeralMetadata": "TestCanaryEphemeralMetadata"}

func TestMapTestsConversion(t *testing.T) {
	m := mapTests(inv(t, baseSrc), inv(t, convertedSrc), canaryRename)

	assert.True(t, m.ok())
	assert.Equal(t, map[string]int{kindUnchanged: 2, kindConverted: 1, kindRenamed: 1}, m.counts())
	assert.Empty(t, m.Added)

	findings, stale := compareBodies(m, nil)
	assert.Empty(t, findings)
	assert.Empty(t, stale)
}

func TestMapTestsProblems(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		head := inv(t, `package e2e
func TestPlain(t *testing.T) {}
`)
		m := mapTests(inv(t, baseSrc), head, nil)
		assert.False(t, m.ok())
		assert.Equal(t, []string{
			"TestBlueGreenSuite/TestEphemeralMetadata",
			"TestCanarySuite/TestEphemeralMetadata",
			"TestCanarySuite/TestScale",
		}, names(m.Missing))
	})

	t.Run("collision without a rename", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {}
func TestEphemeralMetadata(t *testing.T) {}
func TestPlain(t *testing.T) {}
`)
		m := mapTests(inv(t, baseSrc), head, nil)
		assert.False(t, m.ok())
		require.Len(t, m.Collisions, 1)
		assert.Len(t, m.Collisions["test/e2e:TestEphemeralMetadata"], 2)
	})

	t.Run("old and new form both present", func(t *testing.T) {
		head := inv(t, baseSrc+`
func TestScale(t *testing.T) {}
`)
		m := mapTests(inv(t, baseSrc), head, nil)
		assert.False(t, m.ok())
		assert.Equal(t, []string{"TestCanarySuite/TestScale"}, names(m.Duplicated))
	})

	t.Run("added and stale rename", func(t *testing.T) {
		head := inv(t, baseSrc+`
func TestBrandNew(t *testing.T) {}
`)
		m := mapTests(inv(t, baseSrc), head, map[string]string{"TestGoneSuite/TestGone": "TestGone"})
		assert.False(t, m.ok())
		assert.Equal(t, []string{"TestBrandNew"}, names(m.Added))
		assert.Equal(t, []string{"TestGoneSuite/TestGone"}, m.StaleRenames)
	})
}

func TestCompareBodies(t *testing.T) {
	base := inv(t, baseSrc)

	t.Run("changed body is reported with a diff", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	s := newCanaryTest(t)
	s.Given().
		HealthyRollout("@b.yaml").
		When().
		UpdateSpec()
}
`)
		m := mapTests(base, head, nil)
		findings, _ := compareBodies(m, nil)
		require.Len(t, findings, 1)
		assert.False(t, findings[0].accepted())
		assert.Contains(t, findings[0].Diff, "- \t\tHealthyRollout(\"@a.yaml\").")
		assert.Contains(t, findings[0].Diff, "+ \t\tHealthyRollout(\"@b.yaml\").")
	})

	t.Run("an exception by directory and name is for that test alone", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	s := newCanaryTest(t)
	s.Given().
		HealthyRollout("@b.yaml").
		When().
		UpdateSpec()
}
`)
		m := mapTests(base, head, nil)
		findings, _ := compareBodies(m, nil)
		require.Len(t, findings, 1)
		id := findings[0].Pair.Head.id()
		require.NotEqual(t, findings[0].Pair.Head.name(), id)

		findings, stale := compareBodies(m, map[string]string{id: "the manifest was renamed"})
		require.Len(t, findings, 1)
		assert.True(t, findings[0].accepted())
		assert.Equal(t, "the manifest was renamed", findings[0].Reason)
		assert.Empty(t, stale)

		findings, stale = compareBodies(m, map[string]string{"another/dir:TestScale": "not this one"})
		require.Len(t, findings, 1)
		assert.False(t, findings[0].accepted())
		assert.Equal(t, []string{"another/dir:TestScale"}, stale)
	})

	t.Run("missing constructor", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	s.Given().
		HealthyRollout("@a.yaml").
		When().
		UpdateSpec()
}
`)
		findings, _ := compareBodies(mapTests(base, head, nil), nil)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Problem, "not a harness constructor")
	})

	t.Run("constructor variable differs from the receiver", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	e := newCanaryTest(t)
	e.Given()
}
`)
		findings, _ := compareBodies(mapTests(base, head, nil), nil)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Problem, `assigns "e"`)
	})

	t.Run("constructor options count as a difference", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	s := newCanaryTest(t, fixtures.Serial("shares the controller's ConfigMap"))
	s.Given().
		HealthyRollout("@a.yaml").
		When().
		UpdateSpec()
}
`)
		findings, _ := compareBodies(mapTests(base, head, nil), nil)
		require.Len(t, findings, 1)
		assert.Empty(t, findings[0].Diff, "the body itself is unchanged")
		assert.Contains(t, findings[0].Problem, `options: fixtures.Serial("shares the controller's ConfigMap")`)

		findings, stale := compareBodies(mapTests(base, head, nil), map[string]string{"TestScale": "has to run alone"})
		require.Len(t, findings, 1)
		assert.True(t, findings[0].accepted())
		assert.Empty(t, stale)
	})

	t.Run("exceptions are accepted and stale ones reported", func(t *testing.T) {
		head := inv(t, `package e2e
func TestScale(t *testing.T) {
	s := newCanaryTest(t)
	s.Given()
}
`)
		findings, stale := compareBodies(mapTests(base, head, nil), map[string]string{
			"TestScale": "sleep replaced by a condition wait",
			"TestOther": "no longer differs",
		})
		require.Len(t, findings, 1)
		assert.True(t, findings[0].accepted())
		assert.Equal(t, []string{"TestOther"}, stale)
	})

	t.Run("unconverted test that changed is reported", func(t *testing.T) {
		head := inv(t, `package e2e
func TestBlueGreenSuite(t *testing.T) { suite.Run(t, &BlueGreenSuite{}) }
func (s *BlueGreenSuite) TestEphemeralMetadata() {
	s.T().Log("changed")
}
`)
		findings, _ := compareBodies(mapTests(base, head, nil), nil)
		require.Len(t, findings, 1)
		assert.Equal(t, "TestBlueGreenSuite/TestEphemeralMetadata", findings[0].Pair.Head.name())
	})
}

func TestLineDiff(t *testing.T) {
	assert.Empty(t, lineDiff("a\nb", "a\nb", 1))
	assert.Equal(t, "  a\n- b\n+ x\n  c\n", lineDiff("a\nb\nc", "a\nx\nc", 1))
	assert.Equal(t, "+ x\n  ...\n- z\n", lineDiff("a\nb\nc\nz", "x\na\nb\nc", 0))
}

const baseJUnit = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites>
	<testsuite name="github.com/argoproj/argo-rollouts/test/e2e">
		<testcase classname="e2e" name="TestCanarySuite"></testcase>
		<testcase classname="e2e" name="TestCanarySuite/TestScale"></testcase>
		<testcase classname="e2e" name="TestCanarySuite/TestEphemeralMetadata"><failure message="Failed"></failure></testcase>
		<testcase classname="e2e" name="TestCanarySuite/TestEphemeralMetadata"></testcase>
		<testcase classname="e2e" name="TestBlueGreenSuite"><skipped message="Skipped"></skipped></testcase>
		<testcase classname="e2e" name="TestPlain"></testcase>
	</testsuite>
</testsuites>`

func TestParseJUnit(t *testing.T) {
	results, err := parseJUnit([]byte(baseJUnit))
	require.NoError(t, err)

	assert.Equal(t, result{Status: statusPass, Attempts: 1}, results["TestCanarySuite/TestScale"])
	flaky := results["TestCanarySuite/TestEphemeralMetadata"]
	assert.Equal(t, result{Status: statusPass, Attempts: 2, Failures: 1}, flaky)
	assert.True(t, flaky.flaky())
	assert.Equal(t, statusSkip, results["TestBlueGreenSuite"].Status)

	bare, err := parseJUnit([]byte(`<testsuite><testcase name="TestA"><error/></testcase></testsuite>`))
	require.NoError(t, err)
	assert.Equal(t, statusFail, bare["TestA"].Status)
}

func TestStatusOfInheritsSuiteSkip(t *testing.T) {
	results, err := parseJUnit([]byte(baseJUnit))
	require.NoError(t, err)
	byName := inv(t, baseSrc).byName("")

	assert.Equal(t, statusSkip, statusOf(results, byName["TestBlueGreenSuite/TestEphemeralMetadata"]).Status)
	assert.Equal(t, statusPass, statusOf(results, byName["TestCanarySuite/TestScale"]).Status)
	assert.Equal(t, statusNotRun, statusOf(map[string]result{}, byName["TestPlain"]).Status)
}

func TestCompareJUnit(t *testing.T) {
	m := mapTests(inv(t, baseSrc), inv(t, convertedSrc), canaryRename)
	baseResults, err := parseJUnit([]byte(baseJUnit))
	require.NoError(t, err)
	skips := []string{"TestBlueGreenSuite/*"}

	t.Run("same outcome", func(t *testing.T) {
		newResults := map[string]result{
			"TestScale":                   {Status: statusPass},
			"TestCanaryEphemeralMetadata": {Status: statusPass},
			"TestBlueGreenSuite":          {Status: statusSkip},
			"TestPlain":                   {Status: statusPass},
		}
		rep := compareJUnit(m, baseResults, newResults, skips, nil)
		assert.True(t, rep.ok())
		assert.Equal(t, 4, rep.Compared)
		assert.Empty(t, rep.StaleExpectedSkips)
	})

	t.Run("every kind of failure", func(t *testing.T) {
		newResults := map[string]result{
			"TestScale":                                {Status: statusFail},
			"TestCanaryEphemeralMetadata":              {Status: statusSkip},
			"TestBlueGreenSuite/TestEphemeralMetadata": {Status: statusPass, Attempts: 2, Failures: 1},
		}
		rep := compareJUnit(m, baseResults, newResults, skips, nil)
		assert.False(t, rep.ok())
		assert.Equal(t, []string{"TestScale"}, rep.Regressions)
		assert.Equal(t, []string{"TestCanaryEphemeralMetadata"}, rep.NewlySkipped)
		assert.Equal(t, []string{"TestCanaryEphemeralMetadata"}, rep.UnexpectedSkips)
		assert.Equal(t, []string{"TestPlain"}, rep.NotRun)
		assert.Equal(t, []string{"TestBlueGreenSuite/TestEphemeralMetadata"}, rep.NowRuns)
		assert.Equal(t, []string{"TestBlueGreenSuite/TestEphemeralMetadata (1 failed attempts)"}, rep.Flaky)
		assert.Equal(t, skips, rep.StaleExpectedSkips)
	})

	t.Run("only restricts the check", func(t *testing.T) {
		newResults := map[string]result{"TestScale": {Status: statusPass}}
		rep := compareJUnit(m, baseResults, newResults, skips, regexp.MustCompile(`^TestScale$`))
		assert.True(t, rep.ok())
		assert.Equal(t, 1, rep.Compared)
	})
}

func TestCompareJUnitAddedTests(t *testing.T) {
	head := inv(t, baseSrc+`
func TestBrandNew(t *testing.T) {}
func TestKnownFailure(t *testing.T) {}
func TestNeverRan(t *testing.T) {}
`)
	m := mapTests(inv(t, baseSrc), head, nil)
	baseResults, err := parseJUnit([]byte(baseJUnit))
	require.NoError(t, err)
	newResults := map[string]result{}
	for name, r := range baseResults {
		newResults[name] = r
	}
	newResults["TestBrandNew"] = result{Status: statusFail}
	newResults["TestKnownFailure"] = result{Status: statusSkip}

	rep := compareJUnit(m, baseResults, newResults, []string{"TestBlueGreenSuite/*", "TestKnownFailure"}, nil)
	assert.Equal(t, []string{"TestBrandNew"}, rep.Regressions)
	assert.Equal(t, []string{"TestNeverRan"}, rep.NotRun)
	assert.Empty(t, rep.UnexpectedSkips)
	assert.Empty(t, rep.StaleExpectedSkips)
	assert.Equal(t, 7, rep.Compared)

	rep = compareJUnit(m, baseResults, newResults, []string{"TestBlueGreenSuite/*"}, nil)
	assert.Equal(t, []string{"TestKnownFailure"}, rep.UnexpectedSkips)
}

func TestLoadPatterns(t *testing.T) {
	file := filepath.Join(t.TempDir(), "skips.txt")
	require.NoError(t, os.WriteFile(file, []byte("# comment\n\nTestA  # needs AWS\nTestBSuite/*\n"), 0o644))
	patterns, err := loadPatterns(file)
	require.NoError(t, err)
	assert.Equal(t, []string{"TestA", "TestBSuite/*"}, patterns)

	_, ok := matchAny(patterns, "TestBSuite/TestX")
	assert.True(t, ok)
	_, ok = matchAny(patterns, "TestC")
	assert.False(t, ok)

	missing, err := loadPatterns(filepath.Join(t.TempDir(), "absent.txt"))
	require.NoError(t, err)
	assert.Empty(t, missing)
}

func TestCompareKills(t *testing.T) {
	m := mapTests(inv(t, baseSrc), inv(t, convertedSrc), canaryRename)
	baseDir, newDir := t.TempDir(), t.TempDir()
	write := func(dir, bug, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, bug+".xml"), []byte("<testsuites><testsuite>"+body+"</testsuite></testsuites>"), 0o644))
	}
	failed := func(name string) string { return `<testcase name="` + name + `"><failure/></testcase>` }
	passed := func(name string) string { return `<testcase name="` + name + `"></testcase>` }

	// Bug 01 is still caught by the same test.
	write(baseDir, "01-still-caught", failed("TestCanarySuite/TestScale")+passed("TestPlain"))
	write(newDir, "01-still-caught", failed("TestScale")+passed("TestPlain"))
	// Bug 02 was caught before and passes now.
	write(baseDir, "02-lost", failed("TestCanarySuite/TestScale")+passed("TestPlain"))
	write(newDir, "02-lost", passed("TestScale")+failed("TestPlain"))
	// Bug 03 has no new result file.
	write(baseDir, "03-missing", failed("TestPlain"))

	findings, err := compareKills(m, baseDir, newDir, nil)
	require.NoError(t, err)
	require.Len(t, findings, 3)

	assert.True(t, findings[0].ok())
	assert.Equal(t, 1, findings[0].Caught)

	assert.False(t, findings[1].ok())
	assert.Equal(t, []string{"TestScale"}, findings[1].Lost)
	assert.Equal(t, []string{"TestPlain"}, findings[1].Gained)

	assert.True(t, findings[2].Missing)
	assert.False(t, findings[2].ok())

	// A recorded reason accepts the lost test of bug 02. Entries for a test
	// that still fails, for another bug or for a missing result are stale and
	// accept nothing.
	stale := acceptKills(findings, map[string]string{
		"02-lost/TestScale":         "the catch depended on timing",
		"01-still-caught/TestScale": "not needed",
		"02-lost/TestPlain":         "TestPlain did not catch it",
		"03-missing/TestPlain":      "no result is not a reason",
	})
	assert.Equal(t, []string{"01-still-caught/TestScale", "02-lost/TestPlain", "03-missing/TestPlain"}, stale)
	assert.True(t, findings[0].ok())
	assert.Empty(t, findings[0].Accepted)
	assert.True(t, findings[1].ok())
	assert.Equal(t, map[string]string{"TestScale": "the catch depended on timing"}, findings[1].Accepted)
	assert.False(t, findings[2].ok())
}

func TestAcceptKillsNeedsEveryLostTest(t *testing.T) {
	findings := []killFinding{{Bug: "04-two-lost", Caught: 3, Lost: []string{"TestA", "TestB"}}}
	stale := acceptKills(findings, map[string]string{"04-two-lost/TestA": "explained"})
	assert.Empty(t, stale)
	assert.False(t, findings[0].ok(), "TestB has no reason")
}

const suiteSrc = `package e2e

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// CanarySuite tests canaries.
type CanarySuite struct {
	fixtures.E2ESuite
}

func TestCanarySuite(t *testing.T) {
	suite.Run(t, new(CanarySuite))
}

func (s *CanarySuite) SetupSuite() {
	s.E2ESuite.SetupSuite()
	s.ApplyManifests("@functional/analysistemplate-sleep-job.yaml")
}

// TestScale checks scaling.
func (s *CanarySuite) TestScale() {
	s.Given().
		HealthyRollout("@a.yaml").
		Then().
		Assert(func(t *fixtures.Then) {
			s.T().Log("checked")
		})
}

func (s *CanarySuite) TestEphemeralMetadata() {
	s.T().Log("canary")
}
`

func TestConvertSuite(t *testing.T) {
	renames := map[string]string{"TestCanarySuite/TestEphemeralMetadata": "TestCanaryEphemeralMetadata"}
	out, err := convertSuite("test/e2e/x_test.go", []byte(suiteSrc), "CanarySuite", renames)
	require.NoError(t, err)

	assert.Equal(t, `package e2e

import (
	"testing"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// newCanaryTest sets up one test. It does what CanarySuite.SetupSuite did once for the whole suite.
func newCanaryTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	s.ApplyManifests("@functional/analysistemplate-sleep-job.yaml")
	return s
}

// TestScale checks scaling.
func TestScale(t *testing.T) {
	s := newCanaryTest(t)
	s.Given().
		HealthyRollout("@a.yaml").
		Then().
		Assert(func(t *fixtures.Then) {
			s.T().Log("checked")
		})
}

func TestCanaryEphemeralMetadata(t *testing.T) {
	s := newCanaryTest(t)
	s.T().Log("canary")
}
`, string(out))

	// The checks the migration relies on accept the generated code as is.
	base := inv(t, suiteSrc)
	head, err := buildInventory([]sourceFile{{Path: "test/e2e/x_test.go", Src: out}})
	require.NoError(t, err)
	m := mapTests(base, head, renames)
	assert.True(t, m.ok())
	findings, _ := compareBodies(m, nil)
	assert.Empty(t, findings)
}

func TestConvertSuiteRefusals(t *testing.T) {
	t.Run("suite hook other than SetupSuite", func(t *testing.T) {
		_, err := convertSuite("x_test.go", []byte(suiteSrc+"\nfunc (s *CanarySuite) TearDownSuite() {}\n"), "CanarySuite", nil)
		assert.ErrorContains(t, err, "suite hook TearDownSuite")
	})
	t.Run("unknown suite", func(t *testing.T) {
		_, err := convertSuite("x_test.go", []byte(suiteSrc), "OtherSuite", nil)
		assert.ErrorContains(t, err, "not found")
	})
	t.Run("setup that does not call the embedded setup first", func(t *testing.T) {
		src := strings.Replace(suiteSrc, "\ts.E2ESuite.SetupSuite()\n", "", 1)
		_, err := convertSuite("x_test.go", []byte(src), "CanarySuite", nil)
		assert.ErrorContains(t, err, "does not start with")
	})
}

const helperSuiteSrc = `package e2e

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

type APISIXSuite struct {
	fixtures.E2ESuite
}

func TestAPISIXSuite(t *testing.T) {
	suite.Run(t, new(APISIXSuite))
}

func (a *APISIXSuite) SetupSuite() {
	a.E2ESuite.SetupSuite()
	if !a.ApisixEnabled {
		a.T().SkipNow()
	}
}

func (s *APISIXSuite) TestSetWeight() {
	s.Given().Then().Assert(func(t *fixtures.Then) {
		s.check(t, 5)
		assertRoute(s, "stable")
	})
}

// check compares weights.
func (s *APISIXSuite) check(t *fixtures.Then, weight int64) {
	_ = weight
}

func assertRoute(s *APISIXSuite, name string) {
	_ = name
}
`

func TestConvertSuiteWithHelpers(t *testing.T) {
	out, err := convertSuite("test/e2e/x_test.go", []byte(helperSuiteSrc), "APISIXSuite", nil)
	require.NoError(t, err)

	assert.Equal(t, `package e2e

import (
	"testing"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// apisixTest is the environment of one test, with the helpers APISIXSuite had.
type apisixTest struct {
	*fixtures.Test
}

// newAPISIXTest sets up one test. It does what APISIXSuite.SetupSuite did once for the whole suite.
func newAPISIXTest(t *testing.T) *apisixTest {
	a := &apisixTest{fixtures.New(t)}
	if !a.ApisixEnabled {
		a.T().SkipNow()
	}
	return a
}

func TestSetWeight(t *testing.T) {
	s := newAPISIXTest(t)
	s.Given().Then().Assert(func(t *fixtures.Then) {
		s.check(t, 5)
		assertRoute(s, "stable")
	})
}

// check compares weights.
func (s *apisixTest) check(t *fixtures.Then, weight int64) {
	_ = weight
}

func assertRoute(s *apisixTest, name string) {
	_ = name
}
`, string(out))

	base := inv(t, helperSuiteSrc)
	head, err := buildInventory([]sourceFile{{Path: "test/e2e/x_test.go", Src: out}})
	require.NoError(t, err)
	m := mapTests(base, head, nil)
	assert.True(t, m.ok())
	findings, _ := compareBodies(m, nil)
	assert.Empty(t, findings)
}

func TestConvertSuiteHelperFuncOnly(t *testing.T) {
	// A suite with no SetupSuite and no helper methods, only a helper function
	// that takes the suite: the function takes *fixtures.Test afterwards.
	src := `package e2e

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

type AWSSuite struct {
	fixtures.E2ESuite
}

func TestAWSSuite(t *testing.T) {
	suite.Run(t, new(AWSSuite))
}

func (s *AWSSuite) TestALB() {
	assertWeights(s, 1)
}

func assertWeights(s *AWSSuite, w int64) {}
`
	out, err := convertSuite("test/e2e/x_test.go", []byte(src), "AWSSuite", nil)
	require.NoError(t, err)
	assert.Contains(t, string(out), "// newAWSTest sets up one test.\nfunc newAWSTest(t *testing.T) *fixtures.Test {\n\ts := fixtures.New(t)\n\treturn s\n}")
	assert.Contains(t, string(out), "func assertWeights(s *fixtures.Test, w int64) {}")
	assert.NotContains(t, string(out), "AWSSuite")
}

func TestLowerCamel(t *testing.T) {
	assert.Equal(t, "blueGreen", lowerCamel("BlueGreen"))
	assert.Equal(t, "apisix", lowerCamel("APISIX"))
	assert.Equal(t, "aws", lowerCamel("AWS"))
	assert.Equal(t, "appMesh", lowerCamel("AppMesh"))
	assert.Equal(t, "smiIngress", lowerCamel("SMIIngress"))
	assert.Equal(t, "canary", lowerCamel("Canary"))
}

func TestConvertSuiteAcrossFiles(t *testing.T) {
	// One of the suite's tests, and a helper function that takes the suite,
	// live in a second file.
	other := `package e2e

import "github.com/argoproj/argo-rollouts/test/fixtures"

func (s *CanarySuite) TestElsewhere() {
	s.T().Log("elsewhere")
	assertSomething(s)
}

func assertSomething(s *CanarySuite) {}

func (s *OtherSuite) TestUntouched() {}
`
	files := []sourceFile{
		{Path: "test/e2e/canary_test.go", Src: []byte(suiteSrc)},
		{Path: "test/e2e/other_test.go", Src: []byte(other)},
		{Path: "test/e2e/unrelated_test.go", Src: []byte("package e2e\n\nfunc TestPlainAlready(t *testing.T) {}\n")},
	}
	out, err := convertSuiteFiles(files, "CanarySuite", nil)
	require.NoError(t, err)

	assert.Len(t, out, 2, "the unrelated file is not rewritten")
	assert.Contains(t, string(out["test/e2e/canary_test.go"]), "func newCanaryTest(t *testing.T) *fixtures.Test {")
	assert.Equal(t, `package e2e

import "github.com/argoproj/argo-rollouts/test/fixtures"

func TestElsewhere(t *testing.T) {
	s := newCanaryTest(t)
	s.T().Log("elsewhere")
	assertSomething(s)
}

func assertSomething(s *fixtures.Test) {}

func (s *OtherSuite) TestUntouched() {}
`, string(out["test/e2e/other_test.go"]))
}

func TestConvertSuiteKeepsFormattingOfUntouchedCode(t *testing.T) {
	// The file is not gofmt-clean: the body has an operator spacing and an
	// indentation that gofmt would change. The conversion must leave both.
	src := `package e2e

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

type DurationSuite struct {
	fixtures.E2ESuite
}

func (s *DurationSuite) TestWait() {
	s.Given().
		  Sleep(1 * time.Second).
		Then()
}

func TestDurationSuite(t *testing.T) {
	suite.Run(t, new(DurationSuite))
}
`
	out, err := convertSuite("test/e2e/duration_test.go", []byte(src), "DurationSuite", nil)
	require.NoError(t, err)
	assert.Equal(t, `package e2e

import (
	"testing"
	"time"

	"github.com/argoproj/argo-rollouts/test/fixtures"
)

// newDurationTest sets up one test.
func newDurationTest(t *testing.T) *fixtures.Test {
	s := fixtures.New(t)
	return s
}

func TestWait(t *testing.T) {
	s := newDurationTest(t)
	s.Given().
		  Sleep(1 * time.Second).
		Then()
}
`, string(out))
}

func TestDropImport(t *testing.T) {
	const drop = "github.com/stretchr/testify/suite"
	cases := map[string][2]string{
		"alone in its group": {
			"import (\n\t\"testing\"\n\n\t\"" + drop + "\"\n\n\t\"example.com/x\"\n)\n",
			"import (\n\t\"testing\"\n\n\t\"example.com/x\"\n)\n",
		},
		"last in the block": {
			"import (\n\t\"testing\"\n\n\t\"" + drop + "\"\n)\n",
			"import (\n\t\"testing\"\n)\n",
		},
		"inside a group": {
			"import (\n\t\"example.com/a\"\n\t\"" + drop + "\"\n\t\"example.com/z\"\n)\n",
			"import (\n\t\"example.com/a\"\n\t\"example.com/z\"\n)\n",
		},
		"not imported": {
			"import (\n\t\"testing\"\n)\n",
			"import (\n\t\"testing\"\n)\n",
		},
	}
	for name, c := range cases {
		assert.Equal(t, c[1], dropImport(c[0], drop), name)
	}
}

func TestCheckSkips(t *testing.T) {
	results, err := parseJUnit([]byte(`<testsuites><testsuite>
<testcase name="TestRuns"/>
<testcase name="TestNeedsALB"><skipped/></testcase>
<testcase name="TestTable"><skipped/></testcase>
<testcase name="TestTable/case_one"><skipped/></testcase>
<testcase name="TestSurprise"><skipped/></testcase>
<testcase name="TestMixed/skipped_case"><skipped/></testcase>
</testsuite></testsuites>`))
	require.NoError(t, err)

	unexpected, unused := checkSkips(results, []string{"TestNeedsALB", "TestTable", "TestStepPlugin*"})
	assert.Equal(t, []string{"TestMixed/skipped_case", "TestSurprise"}, unexpected)
	assert.Equal(t, []string{"TestStepPlugin*"}, unused)
}

func TestParseCoverProfile(t *testing.T) {
	profile := `mode: set
example.com/m/pkg/a.go:10.2,12.16 3 1
example.com/m/pkg/a.go:12.16,14.3 1 0
example.com/m/pkg/a.go:20.2,20.30 1 0
example.com/m/pkg/a.go:20.2,20.30 1 1

example.com/m/a dir/b.go:5.1,6.2 2 1
`
	statements, covered, err := parseCoverProfile(strings.NewReader(profile))
	require.NoError(t, err)
	assert.Equal(t, map[string]int{
		"example.com/m/pkg/a.go:10.2,12.16": 3,
		"example.com/m/pkg/a.go:12.16,14.3": 1,
		"example.com/m/pkg/a.go:20.2,20.30": 1,
		"example.com/m/a dir/b.go:5.1,6.2":  2,
	}, statements)
	assert.Equal(t, map[string]bool{
		"example.com/m/pkg/a.go:10.2,12.16": true,
		// Listed twice, once with a count: covered.
		"example.com/m/pkg/a.go:20.2,20.30": true,
		"example.com/m/a dir/b.go:5.1,6.2":  true,
	}, covered)

	_, _, err = parseCoverProfile(strings.NewReader("mode: set\nnot a profile line\n"))
	assert.Error(t, err)

	assert.Equal(t, "example.com/m/pkg/a.go", blockFile("example.com/m/pkg/a.go:10.2,12.16"))
	start, end := blockLines("example.com/m/pkg/a.go:10.2,12.16")
	assert.Equal(t, 10, start)
	assert.Equal(t, 12, end)
}

func TestFindCoverGaps(t *testing.T) {
	old := perTestCoverage{
		Statements: map[string]int{
			"m/pkg/a.go:10.2,12.16": 3,
			"m/pkg/a.go:30.2,31.5":  2,
			"m/pkg/a.go:5.2,6.5":    1,
			"m/util/u.go:7.1,8.2":   4,
		},
		Tests: map[string][]string{
			"TestOne": {"m/pkg/a.go:10.2,12.16", "m/pkg/a.go:30.2,31.5", "m/util/u.go:7.1,8.2"},
			"TestTwo": {"m/pkg/a.go:10.2,12.16", "m/pkg/a.go:5.2,6.5"},
		},
	}
	replacements := map[string]bool{"m/pkg/a.go:10.2,12.16": true}

	report := findCoverGaps(old, replacements, nil, nil)
	assert.Equal(t, 4, report.OldBlocks)
	assert.Equal(t, 10, report.OldStatements)
	// Sorted by file, then by line: line 5 comes before line 30.
	assert.Equal(t, []coverGap{
		{Block: "m/pkg/a.go:5.2,6.5", Statements: 1, Tests: []string{"TestTwo"}},
		{Block: "m/pkg/a.go:30.2,31.5", Statements: 2, Tests: []string{"TestOne"}},
		{Block: "m/util/u.go:7.1,8.2", Statements: 4, Tests: []string{"TestOne"}},
	}, report.Gaps)
	assert.Equal(t, 7, report.gapStatements())

	// Only one file.
	report = findCoverGaps(old, replacements, regexp.MustCompile(`/pkg/`), nil)
	assert.Equal(t, 3, report.OldBlocks)
	assert.Len(t, report.Gaps, 2)

	// Only the tests that are to be deleted now.
	report = findCoverGaps(old, replacements, nil, map[string]bool{"TestTwo": true})
	assert.Equal(t, 2, report.OldBlocks)
	assert.Equal(t, []coverGap{{Block: "m/pkg/a.go:5.2,6.5", Statements: 1, Tests: []string{"TestTwo"}}}, report.Gaps)

	// Everything covered: no gaps.
	all := map[string]bool{}
	for block := range old.Statements {
		all[block] = true
	}
	assert.Empty(t, findCoverGaps(old, all, nil, nil).Gaps)
}

func TestCheckLedger(t *testing.T) {
	base := map[string]bool{"TestA": true, "TestB": true, "TestC": true, "TestD": true, "TestKept": true}
	head := map[string]bool{"TestB": true, "TestKept": true, "TestPure": true}
	now := map[string]bool{
		"pkg:TestB": true, "pkg:TestKept": true, "pkg:TestPure": true,
		"test/e2e:TestScenario": true, "test/e2e:TestOld": true,
	}
	exists := func(target string) bool { return now[target] }

	good := map[string]ledgerRow{
		"TestA":    {Scenario: "test/e2e:TestScenario"},
		"TestB":    {Unit: "pkg:TestPure"},
		"TestC":    {Covered: "test/e2e:TestOld, test/e2e:TestScenario"},
		"TestD":    {Dropped: "asserts only the order of two calls"},
		"TestKept": {Unit: "pkg:TestKept"},
	}
	report := checkLedger("pkg", good, base, head, exists)
	assert.Empty(t, report.Problems)
	assert.True(t, report.ok())
	assert.Equal(t, map[string]int{"scenario": 1, "unit": 2, "covered": 1, "dropped": 1}, report.Counts)
	// TestB still exists although its row replaces it; TestKept names itself.
	assert.Equal(t, []string{"pkg:TestB"}, report.Pending)

	problems := func(change func(rows map[string]ledgerRow), head map[string]bool) []string {
		rows := map[string]ledgerRow{}
		for name, row := range good {
			rows[name] = row
		}
		change(rows)
		return checkLedger("pkg", rows, base, head, exists).Problems
	}
	contains := func(problems []string, text string) {
		t.Helper()
		assert.Contains(t, strings.Join(problems, "\n"), text)
	}

	contains(problems(func(rows map[string]ledgerRow) { delete(rows, "TestA") }, head),
		"pkg:TestA was a test at the baseline and has no row")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestTypo"] = ledgerRow{Dropped: "x"} }, head),
		"pkg:TestTypo has a row but is a test neither at the baseline nor now")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestA"] = ledgerRow{} }, head),
		"this one has none of them")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestA"] = ledgerRow{Note: "only a note"} }, head),
		"this one has none of them")
	contains(problems(func(rows map[string]ledgerRow) {
		rows["TestA"] = ledgerRow{Scenario: "test/e2e:TestScenario", Dropped: "and dropped"}
	}, head), "a test is either dropped or replaced; this row has dropped, scenario")

	// A test can be replaced by tests of more than one kind. Each is checked.
	both := map[string]ledgerRow{}
	for name, row := range good {
		both[name] = row
	}
	both["TestA"] = ledgerRow{Scenario: "test/e2e:TestScenario", Unit: "pkg:TestPure", Covered: "test/e2e:TestOld"}
	report = checkLedger("pkg", both, base, head, exists)
	assert.Empty(t, report.Problems)
	assert.Equal(t, map[string]int{"scenario": 1, "unit": 3, "covered": 2, "dropped": 1}, report.Counts)
	contains(problems(func(rows map[string]ledgerRow) {
		rows["TestA"] = ledgerRow{Scenario: "test/e2e:TestScenario", Unit: "pkg:TestGone"}
	}, head), "pkg:TestA: pkg:TestGone does not exist")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestA"] = ledgerRow{Scenario: "test/e2e:TestGone"} }, head),
		"pkg:TestA: test/e2e:TestGone does not exist")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestA"] = ledgerRow{Scenario: "TestScenario"} }, head),
		"is not of the form <dir>:<TestName>")
	contains(problems(func(rows map[string]ledgerRow) { rows["TestKept"] = ledgerRow{Covered: "pkg:TestKept"} }, head),
		"only a unit row can name the test itself")

	// A test that is new, has no row and replaces nothing.
	withStray := map[string]bool{"TestB": true, "TestKept": true, "TestPure": true, "TestStray": true}
	contains(problems(func(rows map[string]ledgerRow) {}, withStray),
		"pkg:TestStray is a test now, has no row, and no row names it as a replacement")
}
