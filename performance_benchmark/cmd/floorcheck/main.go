// Command floorcheck runs declarative, reproducible voice-loop and floor-control E2E
// scenarios over WebRTC, saves stereo recordings and event traces, and validates every
// scenario programmatically.
//
// Usage:
//
//	go run -tags webrtc ./cmd/floorcheck run -scenarios scenarios/ -out out/floorcheck
//	go run ./cmd/floorcheck replay out/floorcheck
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/floorcheck"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: floorcheck <run|replay> [flags]\n")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		os.Exit(runCmd(os.Args[2:]))
	case "replay":
		os.Exit(replayCmd(os.Args[2:]))
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q (want run or replay)\n", os.Args[1])
		os.Exit(2)
	}
}

func runCmd(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	scenariosPath := fs.String("scenarios", "scenarios", "scenario YAML file or directory")
	filter := fs.String("filter", "", "substring filter on scenario name")
	outDir := fs.String("out", "out/floorcheck", "output directory for recordings, traces, and reports")
	cacheDir := fs.String("cache", ".cache/floorcheck/clips", "content-addressed WAV clip cache directory")
	writeMP3 := fs.Bool("mp3", true, "also encode call_stereo.mp3 via ffmpeg when available")
	sttOverride := fs.String("stt", "", "override scenario STT target")
	llmOverride := fs.String("llm", "", "override scenario LLM target")
	ttsOverride := fs.String("tts", "", "override scenario TTS target")
	timeout := fs.Duration("timeout", 4*time.Minute, "per-scenario timeout")
	_ = fs.Parse(args)

	scenarios, err := floorcheck.LoadDir(*scenariosPath, *filter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load scenarios: %v\n", err)
		return 1
	}
	cache := floorcheck.NewClipCache(*cacheDir, os.Getenv("ELEVENLABS_API_KEY"))

	failed := 0
	for _, sc := range scenarios {
		fmt.Printf("=== RUN %s ===\n", sc.Name)
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		report, err := floorcheck.Run(ctx, sc, floorcheck.RunOptions{
			OutDir:      *outDir,
			Cache:       cache,
			WriteMP3:    *writeMP3,
			STTOverride: *sttOverride,
			LLMOverride: *llmOverride,
			TTSOverride: *ttsOverride,
		})
		cancel()
		if err != nil {
			if report.Name != "" {
				printReport(report)
			}
			fmt.Printf("ERROR %s: %v\n", sc.Name, err)
			failed++
			continue
		}
		printReport(report)
		if !report.Passed {
			failed++
		}
	}
	if failed > 0 {
		fmt.Printf("\nFAIL: %d/%d scenarios failed\n", failed, len(scenarios))
		return 1
	}
	fmt.Printf("\nPASS: %d/%d scenarios passed\n", len(scenarios), len(scenarios))
	return 0
}

func replayCmd(args []string) int {
	if len(args) < 1 {
		fmt.Fprintf(os.Stderr, "usage: floorcheck replay <out-dir>\n")
		return 2
	}
	root := args[0]
	entries, err := os.ReadDir(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", root, err)
		return 1
	}
	total, failed := 0, 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		scRaw, err := os.ReadFile(filepath.Join(dir, "scenario.json"))
		if err != nil {
			continue
		}
		var sc floorcheck.Scenario
		if err := json.Unmarshal(scRaw, &sc); err != nil {
			fmt.Fprintf(os.Stderr, "decode %s/scenario.json: %v\n", dir, err)
			failed++
			continue
		}
		events, err := floorcheck.ReadTrace(filepath.Join(dir, "events.jsonl"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s/events.jsonl: %v\n", dir, err)
			failed++
			continue
		}
		total++
		report := floorcheck.Evaluate(sc, "", events)
		if _, err := os.Stat(filepath.Join(dir, "call_stereo.mp3")); err == nil {
			report.AudioPath = filepath.Join(dir, "call_stereo.mp3")
		} else if _, err := os.Stat(filepath.Join(dir, "call_stereo.wav")); err == nil {
			report.AudioPath = filepath.Join(dir, "call_stereo.wav")
		}
		printReport(report)
		if !report.Passed {
			failed++
		}
	}
	if total == 0 {
		fmt.Fprintf(os.Stderr, "no saved runs found in %s\n", root)
		return 1
	}
	if failed > 0 {
		fmt.Printf("\nREPLAY FAIL: %d/%d scenarios failed\n", failed, total)
		return 1
	}
	fmt.Printf("\nREPLAY PASS: %d/%d scenarios passed\n", total, total)
	return 0
}

func printReport(r floorcheck.ScenarioReport) {
	status := "PASS"
	if !r.Passed {
		status = "FAIL"
	}
	fmt.Printf("[%s] %s (call=%s)\n", status, r.Name, r.CallID)
	if r.AudioPath != "" {
		fmt.Printf("  audio: %s\n", r.AudioPath)
	}
	for _, st := range r.Steps {
		mark := "OK"
		if !st.Passed {
			mark = "FAIL"
		}
		fmt.Printf("  %-4s %-30s ints=%d heard=%d resp=%d fcs=%d cut=%dms aresp=%dms rt=%.0fms\n",
			mark, st.ID, st.Interrupts, len(st.Heard), len(st.Responded), st.FloorChecks,
			st.AudioCutMs, st.AudioResponseMs, st.MaxRoundtripMs)
		for _, a := range st.Assertions {
			if !a.Passed {
				fmt.Printf("       FAIL %s (%s)\n", a.Name, a.Details)
			}
		}
	}
}
