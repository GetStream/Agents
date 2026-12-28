// Package redisscript runs a Lua script once or many times in one round trip.
//
// rueidis' own Lua.ExecMulti sends SCRIPT LOAD to every node before each batch, so a batch is
// never fewer than two round trips. A Script sends the batch as EVALSHA, and EVAL only for the
// calls Redis answered NOSCRIPT, which it does only after a restart or a flush.
package redisscript

import (
	"context"
	"crypto/sha1" //nolint:gosec // EVALSHA names a script by its SHA-1
	"encoding/hex"

	"github.com/redis/rueidis"
)

// Script is one Lua script.
type Script struct {
	lua    *rueidis.Lua
	source string
	sha1   string
}

// New returns the script with source.
func New(source string) *Script {
	sum := sha1.Sum([]byte(source))
	return &Script{lua: rueidis.NewLuaScript(source), source: source, sha1: hex.EncodeToString(sum[:])}
}

// Exec runs the script once.
func (s *Script) Exec(ctx context.Context, client rueidis.Client, keys, args []string) rueidis.RedisResult {
	return s.lua.Exec(ctx, client, keys, args)
}

// ExecAlong runs the script and the along commands in one round trip. The along commands run even
// if the script fails. Redis gets the script source in a second round trip only when it does not
// have the script yet. The answers are the script's first, then one per along command. On a Redis
// Cluster the script's keys must share one slot. The along commands may use keys in any slot.
func (s *Script) ExecAlong(ctx context.Context, client rueidis.Client, keys, args []string, along ...rueidis.Completed) []rueidis.RedisResult {
	commands := append(rueidis.Commands{
		client.B().Evalsha().Sha1(s.sha1).Numkeys(int64(len(keys))).Key(keys...).Arg(args...).Build(),
	}, along...)
	results := client.DoMulti(ctx, commands...)
	if redisErr, ok := rueidis.IsRedisErr(results[0].Error()); ok && redisErr.IsNoScript() {
		results[0] = client.Do(ctx, client.B().Eval().Script(s.source).Numkeys(int64(len(keys))).Key(keys...).Arg(args...).Build())
	}
	return results
}

// ExecMulti runs the script once per call, in one round trip, and a second only for the calls
// Redis did not have the script for. The answers are in the order of the calls.
func (s *Script) ExecMulti(ctx context.Context, client rueidis.Client, calls ...rueidis.LuaExec) []rueidis.RedisResult {
	if len(calls) == 0 {
		return nil
	}
	commands := make(rueidis.Commands, len(calls))
	for i, call := range calls {
		commands[i] = client.B().Evalsha().Sha1(s.sha1).Numkeys(int64(len(call.Keys))).Key(call.Keys...).Arg(call.Args...).Build()
	}
	results := client.DoMulti(ctx, commands...)
	var missing []int
	for i, result := range results {
		if redisErr, ok := rueidis.IsRedisErr(result.Error()); ok && redisErr.IsNoScript() {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return results
	}
	commands = make(rueidis.Commands, len(missing))
	for j, i := range missing {
		commands[j] = client.B().Eval().Script(s.source).Numkeys(int64(len(calls[i].Keys))).Key(calls[i].Keys...).Arg(calls[i].Args...).Build()
	}
	for j, result := range client.DoMulti(ctx, commands...) {
		results[missing[j]] = result
	}
	return results
}
