//go:build race

package extract

// raceDetector is true in a build with -race, which slows parsing a million XML tokens ~15x.
const raceDetector = true
