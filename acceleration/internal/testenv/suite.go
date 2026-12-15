package testenv

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv/parallel"
)

// SequentialTests is an alias for parallel.SequentialTests.
type SequentialTests = parallel.SequentialTests

// RunParallelSuite forwards to parallel.RunParallelSuite for integration suites that already
// import testenv. Unit-test packages should import internal/testenv/parallel directly so they
// do not trigger testenv's integration-environment init().
func RunParallelSuite[T suite.TestingSuite](t *testing.T, workers int, makeWorker func(worker int) T) {
	parallel.RunParallelSuite(t, workers, makeWorker)
}
