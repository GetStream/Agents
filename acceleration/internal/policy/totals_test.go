//go:build integration

package policy

import (
	"context"
	_ "embed"
	"os"
	"strconv"
	"testing"

	"github.com/redis/rueidis"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv/redisready"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage/usagetest"
)

// These are copies of the previous release's scripts. Its routers keep running them during a
// deploy, so the parity tests compare this release's scripts with them.
var (
	//go:embed testdata/base_holds.lua
	baseHolds string
	//go:embed testdata/base_reserve.lua
	baseReserve string
)

type HoldTotalsSuite struct {
	suite.Suite
	ctx    context.Context
	client rueidis.Client
}

func TestHoldTotalsSuite(t *testing.T) { suite.Run(t, new(HoldTotalsSuite)) }

func (s *HoldTotalsSuite) SetupSuite() {
	address := os.Getenv("ROUTER_REDIS_ADDR")
	if address == "" {
		s.T().Skip("ROUTER_REDIS_ADDR is not set")
	}
	s.ctx = context.Background()
	client, err := redisready.NewClient(rueidis.ClientOption{InitAddress: []string{address}, SelectDB: usagetest.RedisDB, DisableCache: true})
	s.Require().NoError(err)
	s.T().Cleanup(client.Close)
	s.client = client
}

// keys are a new hash of holds and the hash of its routers' totals, deleted after the test.
func (s *HoldTotalsSuite) keys() (holds, totals string) {
	holds = holdPrefix + ":{totals-" + newID().String() + "}:organization"
	totals = totalsKey(holds)
	s.T().Cleanup(func() {
		_ = s.client.Do(context.WithoutCancel(s.ctx), s.client.B().Del().Key(holds, totals).Build()).Error()
	})
	return holds, totals
}

// script is one call of a script's source.
type script struct {
	source     string
	keys, args []string
}

// atOnce runs the calls in one MULTI and answers each call's reply and the time Redis gave them,
// in unix ms. Redis answers TIME with one value for a whole MULTI, so every call stamps the same
// expiries.
func (s *HoldTotalsSuite) atOnce(calls ...script) ([]rueidis.RedisMessage, int64) {
	var replies []rueidis.RedisMessage
	s.Require().NoError(s.client.Dedicated(func(c rueidis.DedicatedClient) error {
		commands := rueidis.Commands{c.B().Multi().Build()}
		for _, call := range calls {
			commands = append(commands, c.B().Eval().Script(call.source).Numkeys(int64(len(call.keys))).Key(call.keys...).Arg(call.args...).Build())
		}
		commands = append(commands, c.B().Time().Build(), c.B().Exec().Build())
		results := c.DoMulti(s.ctx, commands...)
		var err error
		replies, err = results[len(results)-1].ToArray()
		return err
	}))
	s.Require().Len(replies, len(calls)+1)
	at, err := replies[len(calls)].AsStrSlice()
	s.Require().NoError(err)
	seconds, _ := strconv.ParseInt(at[0], 10, 64)
	micros, _ := strconv.ParseInt(at[1], 10, 64)
	return replies[:len(calls)], seconds*1000 + micros/1000
}

// run is one call, which must succeed, with its answer and the time Redis gave it.
func (s *HoldTotalsSuite) run(source string, keys []string, args ...string) ([]int64, int64) {
	replies, now := s.atOnce(script{source, keys, args})
	answer, err := replies[0].AsIntSlice()
	s.Require().NoError(err)
	return answer, now
}

// now is Redis's clock in unix ms.
func (s *HoldTotalsSuite) now() int64 {
	_, now := s.atOnce()
	return now
}

func (s *HoldTotalsSuite) seed(key string, fieldValues ...string) {
	command := s.client.B().Hset().Key(key).FieldValue()
	for i := 0; i < len(fieldValues); i += 2 {
		command = command.FieldValue(fieldValues[i], fieldValues[i+1])
	}
	s.Require().NoError(s.client.Do(s.ctx, command.Build()).Error())
}

func (s *HoldTotalsSuite) hash(key string) map[string]string {
	values, err := s.client.Do(s.ctx, s.client.B().Hgetall().Key(key).Build()).AsStrMap()
	s.Require().NoError(err)
	return values
}

// expiresAt is when key expires in unix ms: -1 when it never does, and -2 when it is gone.
func (s *HoldTotalsSuite) expiresAt(key string) int64 {
	at, err := s.client.Do(s.ctx, s.client.B().Pexpiretime().Key(key).Build()).AsInt64()
	s.Require().NoError(err)
	return at
}

// seedHolds writes the holds every parity test starts from: two live holds of router b, a hold and
// a lease of router a, an expired field and a field no script can read.
func (s *HoldTotalsSuite) seedHolds(now int64, keys ...string) {
	live := ":" + strconv.FormatInt(now+600_000, 10)
	for _, key := range keys {
		s.seed(key, "u1:b", "300"+live, "fold:b", "200"+live, "mine:a", "7000"+live, "lease:a", "7000"+live,
			"gone:b", "5000:1", "junk:b", "x")
	}
}

// sameAsBefore checks that each call of this release answered, and left its hash, as the first
// call (the previous release's) did.
func (s *HoldTotalsSuite) sameAsBefore(replies []rueidis.RedisMessage, base string, head ...string) {
	want, err := replies[0].AsIntSlice()
	s.Require().NoError(err)
	for i, key := range head {
		got, err := replies[i+1].AsIntSlice()
		s.Require().NoError(err)
		s.Equal(want, got, "the answer of %s", key)
		s.Equal(s.hash(base), s.hash(key), "the holds of %s", key)
		s.Equal(s.expiresAt(base), s.expiresAt(key), "the expiry of %s", key)
	}
}

func (s *HoldTotalsSuite) TestTheHoldsScriptChangesTheHoldsAsTheReleaseBefore() {
	for _, c := range []struct {
		changes []string
		answer  []int64
	}{
		{[]string{"mine", "", "new", "400:60000", "u1", "100:30000"}, []int64{500, 5}},
		{nil, []int64{500, 4}},
	} {
		base, _ := s.keys()
		head, _ := s.keys()
		both, totals := s.keys()
		s.seedHolds(s.now(), base, head, both)

		replies, _ := s.atOnce(
			script{baseHolds, []string{base}, append([]string{"a"}, c.changes...)},
			script{holdsLua, []string{head}, append([]string{"a"}, c.changes...)},
			script{holdsLua, []string{both, totals}, append([]string{"a", "500:60000:1"}, c.changes...)},
		)

		answer, err := replies[0].AsIntSlice()
		s.Require().NoError(err)
		s.Equal(c.answer, answer, "router b's two live holds, and the live fields left")
		s.sameAsBefore(replies, base, head, both)
		s.NotContains(s.hash(base), "gone:b", "the expired field is dropped")
	}
}

func (s *HoldTotalsSuite) TestTheReserveScriptChangesTheHoldsAsTheReleaseBefore() {
	for _, c := range []struct {
		why    string
		args   []string
		answer []int64
	}{
		{"a smaller renewal keeps the larger field", []string{"lease", "300:1000", "10000"}, []int64{1, 500}},
		{"router b's hold of the same id is not counted", []string{"u1", "9800:60000", "10000"}, []int64{1, 200}},
		{"a hold past the room is refused", []string{"new", "9501:60000", "10000"}, []int64{0, 500}},
	} {
		base, _ := s.keys()
		head, _ := s.keys()
		both, totals := s.keys()
		s.seedHolds(s.now(), base, head, both)

		replies, _ := s.atOnce(
			script{baseReserve, []string{base}, append([]string{"a"}, c.args...)},
			script{reserveLua, []string{head}, append([]string{"a"}, c.args...)},
			script{reserveLua, []string{both, totals}, append([]string{"a"}, append(c.args, "9000:60000:1")...)},
		)

		answer, err := replies[0].AsIntSlice()
		s.Require().NoError(err)
		s.Equal(c.answer, answer, c.why)
		s.sameAsBefore(replies, base, head, both)
	}
}

func (s *HoldTotalsSuite) TestATotalIsWrittenBesideTheHolds() {
	holds, totals := s.keys()

	answer, now := s.run(holdsLua, []string{holds, totals}, "a", "500:60000:3", "u1", "500:60000")

	s.Equal([]int64{0, 1}, answer)
	s.Equal(map[string]string{"a": "500:" + strconv.FormatInt(now+60_000, 10) + ":3"}, s.hash(totals))
	s.Equal(now+60_000, s.expiresAt(totals), "the hash lives as long as its last field")

	answer, now = s.run(reserveLua, []string{holds, totals}, "a", "u2", "300:30000", "10000", "800:90000:4")

	s.Equal([]int64{1, 0}, answer)
	s.Equal(map[string]string{"a": "800:" + strconv.FormatInt(now+90_000, 10) + ":4"}, s.hash(totals),
		"an admitted reservation writes the router's total with it")
	s.Equal(now+90_000, s.expiresAt(totals))
}

func (s *HoldTotalsSuite) TestAnOlderTotalLeavesTheStoredOne() {
	holds, totals := s.keys()
	s.run(holdsLua, []string{holds, totals}, "b", "200:60000:1")
	s.run(holdsLua, []string{holds, totals}, "a", "500:600000:5")
	stored, expires := s.hash(totals), s.expiresAt(totals)

	s.run(holdsLua, []string{holds, totals}, "a", "100:60000:4")
	s.Equal(stored, s.hash(totals), "a late flush")
	s.run(holdsLua, []string{holds, totals}, "a", "0:60000:4")
	s.Equal(stored, s.hash(totals), "a late flush of nothing")
	answer, _ := s.run(reserveLua, []string{holds, totals}, "a", "u1", "300:60000", "10000", "100:60000:4")
	s.Equal([]int64{1, 0}, answer)
	s.Equal(stored, s.hash(totals), "a late reservation")
	s.Contains(s.hash(holds), "u1:a", "and the reservation's own hold is still written")
	s.Equal(expires, s.expiresAt(totals), "the hash keeps the expiry of the stored total")

	_, now := s.run(holdsLua, []string{holds, totals}, "a", "200:60000:5")
	s.Equal("200:"+strconv.FormatInt(now+60_000, 10)+":5", s.hash(totals)["a"], "the same version is written again")
}

func (s *HoldTotalsSuite) TestATotalOfZeroRemovesTheField() {
	holds, totals := s.keys()
	s.run(holdsLua, []string{holds, totals}, "a", "500:60000:1")
	s.run(holdsLua, []string{holds, totals}, "b", "200:60000:1")
	theirs := s.hash(totals)["b"]

	s.run(holdsLua, []string{holds, totals}, "a", "0:60000:2")
	s.Equal(map[string]string{"b": theirs}, s.hash(totals))

	s.run(holdsLua, []string{holds, totals}, "b", "0:60000:2")
	s.Equal(int64(-2), s.expiresAt(totals), "the hash is gone with its last field")
}

func (s *HoldTotalsSuite) TestTheTotalsOfEveryRouterExpireByRedisClock() {
	holds, totals := s.keys()
	later := strconv.FormatInt(s.now()+600_000, 10)
	s.seed(totals, "b", "900:1:1", "a", "100:1:9", "c", "x", "d", "200:"+later+":1")

	_, now := s.run(holdsLua, []string{holds, totals}, "a", "500:60000:1")

	s.Equal(map[string]string{"a": "500:" + strconv.FormatInt(now+60_000, 10) + ":1", "d": "200:" + later + ":1"}, s.hash(totals),
		"the expired and unreadable fields are gone, and an expired total's version no longer counts")
	s.Equal(later, strconv.FormatInt(s.expiresAt(totals), 10), "the hash lives as long as its last field")
}

func (s *HoldTotalsSuite) TestARefusedReservationWritesNoTotal() {
	holds, totals := s.keys()
	s.seed(totals, "b", "900:1:1")

	answer, _ := s.run(reserveLua, []string{holds, totals}, "a", "u1", "600:60000", "500", "600:60000:1")

	s.Equal([]int64{0, 0}, answer)
	s.Equal(map[string]string{"b": "900:1:1"}, s.hash(totals), "a refused reservation writes nothing, not even a drop")
}

func (s *HoldTotalsSuite) TestAnUnreadableTotalChangesNothing() {
	holds, totals := s.keys()
	s.seed(totals, "b", "900:1:1")

	for _, args := range [][]string{
		{"a"},
		{"a", "", "u1", "300:60000"},
		{"a", "500:60000", "u1", "300:60000"},
		{"a", "-5:60000:1", "u1", "300:60000"},
		{"a", "500:60000:x", "u1", "300:60000"},
	} {
		replies, _ := s.atOnce(script{holdsLua, []string{holds, totals}, args})
		s.ErrorContains(replies[0].Error(), `the total must be "<micros>:<ttl ms>:<version>"`, "%q", args)
	}
	s.Equal(map[string]string{"b": "900:1:1"}, s.hash(totals))
	s.Equal(int64(-2), s.expiresAt(holds), "no hold is written either")
}

func (s *HoldTotalsSuite) TestARouterOfTheReleaseBeforeAndOneOfThisReleaseCountEachOthersHolds() {
	holds, totals := s.keys()
	s.run(holdsLua, []string{holds, totals}, "a", "300:60000:1", "u1", "300:60000")

	answer, _ := s.run(baseHolds, []string{holds}, "b", "u2", "200:60000")
	s.Equal([]int64{300, 2}, answer, "the router before reads this router's hold")
	answer, _ = s.run(holdsLua, []string{holds, totals}, "a", "300:60000:2")
	s.Equal([]int64{200, 2}, answer, "and this router reads the hold of the router before")
	answer, _ = s.run(baseReserve, []string{holds}, "b", "u3", "701:60000", "1000")
	s.Equal([]int64{0, 300}, answer, "the reservation of the router before counts this router's hold")
	answer, _ = s.run(reserveLua, []string{holds, totals}, "a", "u4", "801:60000", "1000", "1101:60000:3")
	s.Equal([]int64{0, 200}, answer, "and a reservation of this router counts the hold of the router before")
}
