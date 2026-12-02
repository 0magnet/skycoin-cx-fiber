package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/skycoin/skycoin-cx/t1-cx-core-opcodetable"
	"github.com/skycoin/skycoin-cx/t4-cx-compiler-astbuild"
	chain "github.com/skycoin/skycoin-cx/t5-cx-runtime-chain"
)

// chainTestExamples is the directory of the chain examples.
const chainTestExamples = "testdata/chain"

func TestMain(m *testing.M) {
	if os.Getenv("CX_TEST_RUN_MAIN") == "1" {
		chainTestNodeMainAdjust()
		os.Exit(chainRun(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// chainSpecDefault is the spec cx chain spec prints.
func chainSpecDefault() chain.Spec {
	return chain.Spec{
		SpecVersion:         chain.SpecVersionCurrent,
		SpecLanguageVersion: opcodetable.LanguageVersionCurrent,
		SpecHeapInitial:     opcodetable.HeapSizeInit,
		SpecHeapMax:         opcodetable.MaxHeapSize,
		SpecStackSize:       opcodetable.StackSize,
		SpecStepLimit:       chain.SpecStepLimitDefault,
	}
}

// chainTestStdoutQuiet runs fn with the standard output of the process going
// to the null device, as the CX programs print.
func chainTestStdoutQuiet(t *testing.T, fn func()) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = null
	defer func() {
		os.Stdout = stdout
		null.Close() //nolint:errcheck,gosec // the null device
	}()
	fn()
}

// chainTestGenesis compiles the chain example name as cx-fiber node does,
// with the memory sizes of spec, and runs its genesis.
func chainTestGenesis(t *testing.T, spec chain.Spec, name string) chain.Step {
	t.Helper()
	chain.SpecMemoryApply(spec)
	astbuild.TemporaryVariableCounter = 0
	if code := chainCompile([]string{filepath.Join(chainTestExamples, name)}); code != 0 {
		t.Fatalf("compile of %s exits with %d", name, code)
	}
	var step chain.Step
	var problem *chain.Refusal
	chainTestStdoutQuiet(t, func() { step, problem = chain.StepGenesis(astbuild.AST, spec) })
	if problem != nil {
		t.Fatalf("genesis of %s: %s", name, problem.RefusalMessage)
	}
	return step
}

// chainTestCalls reads the calls file of the chain example name.
func chainTestCalls(t *testing.T, name string) []chain.Call {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(chainTestExamples, strings.TrimSuffix(name, ".cx")+".calls"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []chain.Call
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		call, problem := chain.CallParse(line)
		if problem != nil {
			t.Fatal(problem.RefusalMessage)
		}
		calls = append(calls, call)
	}
	return calls
}

var (
	chainTestCxOnce  sync.Once
	chainTestCxPath  string
	chainTestCxError error
)

// chainTestCxBuild builds cx once, from the skycoin-cx of go.mod that the
// tool line vendors, for the tests that check cx-fiber against it.
func chainTestCxBuild(t *testing.T) string {
	t.Helper()
	chainTestCxOnce.Do(func() {
		directory, err := os.MkdirTemp("", "cx-fiber-test")
		if err != nil {
			chainTestCxError = err
			return
		}
		chainTestCxPath = filepath.Join(directory, "cx")
		if runtime.GOOS == "windows" {
			chainTestCxPath += ".exe"
		}
		output, err := exec.Command("go", "build", "-o", chainTestCxPath, "github.com/skycoin/skycoin-cx/t11-cx-command-cx").CombinedOutput()
		if err != nil {
			chainTestCxError = err
			chainTestCxPath = string(output)
		}
	})
	if chainTestCxError != nil {
		t.Fatalf("go build cx: %v\n%s", chainTestCxError, chainTestCxPath)
	}
	return chainTestCxPath
}

// chainTestCxRun runs the cx chainTestCxBuild builds with arguments and
// fails the test when it fails.
func chainTestCxRun(t *testing.T, arguments ...string) {
	t.Helper()
	output, err := exec.Command(chainTestCxBuild(t), arguments...).CombinedOutput()
	if err != nil {
		t.Fatalf("cx %s: %v\n%s", strings.Join(arguments, " "), err, output)
	}
}

// TestChainCompileSameAsCx compiles each chain example as cx-fiber node
// does and checks that its genesis state is byte for byte the one cx chain
// genesis writes, so both commands run the same chain.
func TestChainCompileSameAsCx(t *testing.T) {
	if testing.Short() {
		t.Skip("builds cx")
	}
	directory := t.TempDir()
	specPath := filepath.Join(directory, "spec.txt")
	if err := os.WriteFile(specPath, chain.SpecWrite(chainSpecDefault()), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"counter.cx", "contract.cx", "slices.cx", "genetic.cx", "fault.cx"} {
		statePath := filepath.Join(directory, name+".cxstate")
		chainTestCxRun(t, "chain", "genesis", "--spec", specPath, "-o", statePath, filepath.Join(chainTestExamples, name))
		want, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		step := chainTestGenesis(t, chainSpecDefault(), name)
		if !bytes.Equal(step.StepState, want) {
			t.Errorf("%s: the genesis state of cx-fiber differs from that of cx chain genesis", name)
		}
	}
}
