//go:build race

package isolate

// raceEnabled: the race detector maps terabytes of shadow memory, which an
// RLIMIT_DATA would refuse; the limit is not set in such a binary.
const raceEnabled = true
