// Package parallel runs testify suites across a bounded pool of parallel workers.
//
// It lives in its own subpackage with no init() side effects so unit-test packages can
// run suites in parallel without triggering internal/testenv's integration-environment
// bootstrap (which overwrites ROUTER_POSTGRES_DSN and ROUTER_REDIS_ADDR with testing.yaml).
package parallel

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// SequentialTests may be implemented by a suite passed to RunParallelSuite to list test
// method names that must run alone (before any parallel subtest starts) because they mutate
// process-wide state such as environment variables, package variables, or global Prometheus
// counters.
type SequentialTests interface {
	SequentialTests() map[string]bool
}

// RunParallelSuite executes every Test* method on T in parallel across a bounded pool of
// suite instances, preserving the exact TestSuiteName/TestMethodName hierarchy so
// `-run TestSuite/TestMethod` works unchanged.
//
// Each worker's SetupSuite runs on the parent test goroutine before subtests launch, so
// suite-lifetime s.T().Cleanup registrations and TearDownSuite both run after every parallel
// subtest completes. Any methods listed by SequentialTests run first without subT.Parallel(),
// completing (including cleanups) before any parallel subtest starts.
func RunParallelSuite[T suite.TestingSuite](t *testing.T, workers int, makeWorker func(worker int) T) {
	if workers < 1 {
		workers = 1
	}
	slots := make([]T, workers)
	pool := make(chan T, workers)
	for i := range workers {
		s := makeWorker(i)
		s.SetT(t)
		if setupAll, ok := any(s).(suite.SetupAllSuite); ok {
			setupAll.SetupSuite()
		}
		if tearDownAll, ok := any(s).(suite.TearDownAllSuite); ok {
			w := s
			t.Cleanup(func() {
				w.SetT(t)
				tearDownAll.TearDownSuite()
			})
		}
		slots[i] = s
		pool <- s
	}

	var sequential map[string]bool
	if seq, ok := any(slots[0]).(SequentialTests); ok {
		sequential = seq.SequentialTests()
	}

	suiteType := reflect.TypeOf(slots[0])
	suiteName := suiteType.Elem().Name()

	var seqMethods, parMethods []reflect.Method
	for i := range suiteType.NumMethod() {
		method := suiteType.Method(i)
		if !strings.HasPrefix(method.Name, "Test") || method.Type.NumIn() != 1 || method.Type.NumOut() != 0 {
			continue
		}
		if sequential[method.Name] {
			seqMethods = append(seqMethods, method)
		} else {
			parMethods = append(parMethods, method)
		}
	}

	runMethod := func(subT *testing.T, s T, method reflect.Method) {
		s.SetT(subT)
		if setupTest, ok := any(s).(suite.SetupTestSuite); ok {
			setupTest.SetupTest()
		}
		if before, ok := any(s).(suite.BeforeTest); ok {
			before.BeforeTest(suiteName, method.Name)
		}
		if after, ok := any(s).(suite.AfterTest); ok {
			defer after.AfterTest(suiteName, method.Name)
		}
		if tearDown, ok := any(s).(suite.TearDownTestSuite); ok {
			defer tearDown.TearDownTest()
		}
		method.Func.Call([]reflect.Value{reflect.ValueOf(s)})
	}

	for _, method := range seqMethods {
		t.Run(method.Name, func(subT *testing.T) {
			s := <-pool
			subT.Cleanup(func() { pool <- s })
			runMethod(subT, s, method)
		})
	}

	for _, method := range parMethods {
		t.Run(method.Name, func(subT *testing.T) {
			subT.Parallel()
			s := <-pool
			// Registered first so LIFO cleanups return s only after every test-registered
			// Cleanup has finished using the worker's resources.
			subT.Cleanup(func() { pool <- s })
			runMethod(subT, s, method)
		})
	}
}
