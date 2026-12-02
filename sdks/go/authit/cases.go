// Package authit runs the auth matrix in sdks/testdata/auth/cases.yaml against a router, or
// the gateway in front of one, as the reference for every SDK's live suite.
//
// It is configured only through the environment (see Env), and every case it cannot run
// where it is (a later stage, another mode, a missing fixture) is skipped with the reason,
// never passed:
//
//	AUTH_IT_URL=http://127.0.0.1:8187 AUTH_IT_MODE=proxy AUTH_IT_API_KEY=... \
//	AUTH_IT_SIGNER=stream-secret AUTH_IT_SECRET=... AUTH_IT_STAGE=T1 \
//	go test ./authit -run Matrix -v
package authit

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// File is cases.yaml.
type File struct {
	Version int    `yaml:"version"`
	Cases   []Case `yaml:"cases"`
}

// Case is one row of the matrix.
type Case struct {
	ID      string    `yaml:"id"`
	Section string    `yaml:"section"`
	Title   string    `yaml:"title"`
	Runs    []string  `yaml:"runs"`
	Since   string    `yaml:"since"`
	Needs   []string  `yaml:"needs"`
	Gap     bool      `yaml:"gap"`
	Heavy   bool      `yaml:"heavy"`
	Today   []Variant `yaml:"today"`
	Target  []Variant `yaml:"target"`
}

// Variant is how a case is expected to go in some modes.
type Variant struct {
	Modes []string `yaml:"modes"`
	Needs []string `yaml:"needs"`
	Skip  string   `yaml:"skip"`
	Steps []Step   `yaml:"steps"`
}

// Step is one request and what its answer must be.
type Step struct {
	As             string            `yaml:"as"`
	App            string            `yaml:"app"`
	Transport      string            `yaml:"transport"`
	Method         string            `yaml:"method"`
	Path           string            `yaml:"path"`
	Body           any               `yaml:"body"`
	Expect         Expect            `yaml:"expect"`
	Capture        map[string]string `yaml:"capture"`
	Same           map[string]string `yaml:"same"`
	Differs        map[string]string `yaml:"differs"`
	DiffersLiteral map[string]string `yaml:"differs_literal"`
	Header         string            `yaml:"header"`
	Repeat         int               `yaml:"repeat"`
}

// Expect is the statuses a step may answer with, or Authorized: anything but 401 and 403.
type Expect struct {
	Statuses   []int
	Authorized bool
}

// UnmarshalYAML reads a status, a list of them, or the word authorized.
func (e *Expect) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Value == "authorized" {
			e.Authorized = true
			return nil
		}
		status, err := strconv.Atoi(node.Value)
		if err != nil {
			return fmt.Errorf("line %d: expect %q is neither a status nor authorized", node.Line, node.Value)
		}
		e.Statuses = []int{status}
		return nil
	case yaml.SequenceNode:
		return node.Decode(&e.Statuses)
	default:
		return fmt.Errorf("line %d: expect must be a status, a list of statuses or authorized", node.Line)
	}
}

// Admits reports whether status is one the step expects.
func (e Expect) Admits(status int) bool {
	if e.Authorized {
		return status != 401 && status != 403
	}
	return slices.Contains(e.Statuses, status)
}

func (e Expect) String() string {
	if e.Authorized {
		return "authorized (not 401 or 403)"
	}
	return fmt.Sprint(e.Statuses)
}

// Load reads and checks a case file.
func Load(path string) (File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	var file File
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	return file, file.check()
}

var (
	stages      = []string{"T1", "T2", "T3", "T4", "T5"}
	modes       = []string{ModeProxy, ModeAPIKey, ModeNoAuth}
	transports  = []string{"", "http", "ws"}
	credentials = []string{"server", "anonymous", "none", "unknown_key", "bad_signature", "alg_none", "expired", "forged_headers"}
	userKinds   = []string{"server_for:", "user:", "guest:", "token:"}
)

// check refuses a file a runner would misread: an unknown stage, mode or credential, or a
// case with nothing to run and no reason.
func (f File) check() error {
	if f.Version != 1 {
		return fmt.Errorf("cases: version %d, want 1", f.Version)
	}
	seen := map[string]bool{}
	for _, c := range f.Cases {
		if c.ID == "" || seen[c.ID] {
			return fmt.Errorf("cases: missing or repeated id %q", c.ID)
		}
		seen[c.ID] = true
		if !slices.Contains(stages, c.Since) {
			return fmt.Errorf("%s: since %q is not a stage", c.ID, c.Since)
		}
		if len(c.Today) == 0 && len(c.Target) == 0 {
			return fmt.Errorf("%s: neither today nor target", c.ID)
		}
		for _, variant := range append(slices.Clone(c.Today), c.Target...) {
			if len(variant.Modes) == 0 {
				return fmt.Errorf("%s: a variant names no mode", c.ID)
			}
			for _, mode := range variant.Modes {
				if !slices.Contains(modes, mode) {
					return fmt.Errorf("%s: mode %q", c.ID, mode)
				}
			}
			if variant.Skip == "" && len(variant.Steps) == 0 {
				return fmt.Errorf("%s: a variant has neither steps nor skip", c.ID)
			}
			for _, step := range variant.Steps {
				if err := step.check(); err != nil {
					return fmt.Errorf("%s: %w", c.ID, err)
				}
			}
		}
	}
	return nil
}

func (s Step) check() error {
	if s.Method == "" || !strings.HasPrefix(s.Path, "/") {
		return fmt.Errorf("step %s %q: a method and an absolute path are required", s.Method, s.Path)
	}
	if !slices.Contains(transports, s.Transport) {
		return fmt.Errorf("step %s %s: transport %q", s.Method, s.Path, s.Transport)
	}
	if !s.Expect.Authorized && len(s.Expect.Statuses) == 0 {
		return fmt.Errorf("step %s %s: no expect", s.Method, s.Path)
	}
	if slices.Contains(credentials, s.As) {
		return nil
	}
	for _, prefix := range userKinds {
		if strings.HasPrefix(s.As, prefix) {
			return nil
		}
	}
	return fmt.Errorf("step %s %s: credential %q", s.Method, s.Path, s.As)
}

// Plan is what a runner does with one case: run Steps, or skip for Reason.
type Plan struct {
	Case   Case
	Target bool
	Steps  []Step
	// Reason is why the case is skipped, empty when it runs.
	Reason string
	// Gap marks a known-gap case on staging, reported apart from pass and fail.
	Gap bool
}

// Select decides, for every case, what a run in env does with it.
func Select(file File, env Env) []Plan {
	plans := make([]Plan, 0, len(file.Cases))
	for _, c := range file.Cases {
		plans = append(plans, selectCase(c, env))
	}
	return plans
}

func selectCase(c Case, env Env) Plan {
	plan := Plan{Case: c, Target: stageIndex(env.Stage) >= stageIndex(c.Since)}
	plan.Gap = c.Gap && env.Where == "S"
	if !slices.Contains(c.Runs, env.Where) {
		plan.Reason = fmt.Sprintf("runs %v, and this run is %s", c.Runs, env.Where)
		return plan
	}
	if c.Heavy && !env.Heavy {
		plan.Reason = "heavy: set AUTH_IT_HEAVY=1 to run it"
		return plan
	}
	variants, which := c.Today, "today"
	if plan.Target {
		variants, which = c.Target, "target (since "+c.Since+")"
	}
	if len(variants) == 0 {
		plan.Reason = "no " + which + " expectation"
		return plan
	}
	var reasons []string
	for _, variant := range variants {
		if !slices.Contains(variant.Modes, env.Mode) {
			continue
		}
		if variant.Skip != "" {
			reasons = append(reasons, variant.Skip)
			continue
		}
		if missing := env.Missing(append(slices.Clone(c.Needs), variant.Needs...), variant.Steps); missing != "" {
			reasons = append(reasons, missing)
			continue
		}
		plan.Steps = append(plan.Steps, variant.Steps...)
	}
	if len(plan.Steps) == 0 {
		if len(reasons) == 0 {
			reasons = append(reasons, fmt.Sprintf("%s has nothing for mode %s", which, env.Mode))
		}
		plan.Reason = strings.Join(reasons, "; ")
	}
	return plan
}

// stageIndex orders the stages; an unknown one sorts before T1.
func stageIndex(stage string) int { return slices.Index(stages, stage) }
