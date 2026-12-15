//go:build integration

package storetest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/rueidis"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

const (
	defaultMaxOpenConns = 5
	defaultMaxLockConns = 4
)

// unlinkPrefixScript deletes only keys matching ARGV[1] in chunks of 500 via UNLINK so
// parallel suites sharing Redis database 0 never interfere with each other.
const unlinkPrefixScript = `
local keys = redis.call('KEYS', ARGV[1])
for i = 1, #keys, 500 do
  redis.call('UNLINK', unpack(keys, i, math.min(i + 499, #keys)))
end
return #keys
`

type suiteInit interface {
	suite.TestingSuite
	configureStoreTest(name string, worker int)
}

// RunParallel executes a suite embedding Suite, SeededSuite, or ShardedSuite across a bounded
// pool of workers in parallel. Each worker gets its own cloned Postgres database(s) and unique
// Redis DB 0 key prefix. Skips cleanly when ROUTER_POSTGRES_DSN is unset.
func RunParallel[T suiteInit](t *testing.T, name string, workers int, makeSuite func() T) {
	t.Helper()
	if os.Getenv("ROUTER_POSTGRES_DSN") == "" {
		t.Skip("ROUTER_POSTGRES_DSN not set")
	}
	t.Parallel()
	testenv.RunParallelSuite(t, workers, func(worker int) T {
		s := makeSuite()
		s.configureStoreTest(name, worker)
		return s
	})
}

// Suite is a reusable testify suite for store-backed integration tests.
//
// Each Suite instance clones its own dirty-tracked Postgres database from the shared template,
// caps Postgres connections so parallel packages stay within max_connections, and attaches a
// unique Redis key prefix on database 0 when ROUTER_REDIS_ADDR is set. SetupTest cleans only
// dirty tables and keys under RedisPrefix.
type Suite struct {
	suite.Suite

	Ctx         context.Context
	Store       *store.Store
	DSN         string
	RedisPrefix string
	Base        time.Time

	// MaxOpenConns and MaxLockConns override the default pool caps (5 and 4) before SetupSuite.
	MaxOpenConns int
	MaxLockConns int
	// DisableRedis skips attaching Redis even when ROUTER_REDIS_ADDR is set.
	DisableRedis bool
	// Seeded clones a SeededDatabase instead of an empty DirtyTrackedDatabase.
	Seeded bool

	dbName      string
	redisClient rueidis.Client
}

func (s *Suite) configureStoreTest(name string, worker int) {
	clean := sanitizeName(name)
	s.dbName = fmt.Sprintf("%s_w%d", clean, worker)
	s.RedisPrefix = fmt.Sprintf("%s:w%d:%s:", clean, worker, randomHex(4))
}

func (s *Suite) ensureIdentity() {
	if s.dbName == "" {
		clean := sanitizeName(s.T().Name())
		s.dbName = clean
	}
	if s.RedisPrefix == "" {
		s.RedisPrefix = fmt.Sprintf("%s:%s:", s.dbName, randomHex(4))
	}
}

func (s *Suite) poolCaps() (openConns, lockConns int) {
	openConns = s.MaxOpenConns
	if openConns <= 0 {
		openConns = defaultMaxOpenConns
	}
	lockConns = s.MaxLockConns
	if lockConns <= 0 {
		lockConns = defaultMaxLockConns
	}
	return openConns, lockConns
}

func (s *Suite) redisConfig() store.Redis {
	if s.DisableRedis {
		return store.Redis{}
	}
	addr := os.Getenv("ROUTER_REDIS_ADDR")
	if addr == "" {
		return store.Redis{}
	}
	return store.Redis{Address: addr, KeyPrefix: s.RedisPrefix}
}

func (s *Suite) openRedisCleaner(cfg store.Redis) {
	if cfg.Address == "" {
		return
	}
	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress:  []string{cfg.Address},
		DisableCache: true,
	})
	s.Require().NoError(err)
	s.redisClient = client
}

// SetupSuite clones an isolated Postgres database and opens Store with capped connection pools
// and prefix-isolated Redis on DB 0.
func (s *Suite) SetupSuite() {
	baseDSN := os.Getenv("ROUTER_POSTGRES_DSN")
	if baseDSN == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN not set")
	}
	s.ensureIdentity()
	s.Ctx = context.Background()
	s.Base = seedTimestamp

	var err error
	if s.Seeded {
		s.DSN, err = SeededDatabase(s.Ctx, baseDSN, s.dbName)
	} else {
		s.DSN, err = DirtyTrackedDatabase(s.Ctx, baseDSN, s.dbName)
	}
	s.Require().NoError(err)

	openConns, lockConns := s.poolCaps()
	redisCfg := s.redisConfig()
	s.openRedisCleaner(redisCfg)

	s.Store, err = store.OpenShards(store.Options{
		DSN:          s.DSN,
		Redis:        redisCfg,
		MaxOpenConns: openConns,
		MaxLockConns: lockConns,
	})
	s.Require().NoError(err)
}

// SetupTest removes rows written by the previous test (preserving frozen seed rows when Seeded
// is true) and unlinks Redis keys under RedisPrefix.
func (s *Suite) SetupTest() {
	s.Require().NoError(Clean(s.Ctx, s.Store))
	s.CleanRedis()
}

// TearDownSuite cleans prefix-scoped Redis keys and closes Redis and Postgres clients.
func (s *Suite) TearDownSuite() {
	if s.redisClient != nil {
		s.CleanRedis()
		s.redisClient.Close()
		s.redisClient = nil
	}
	if s.Store != nil {
		s.Require().NoError(s.Store.Close())
		s.Store = nil
	}
}

// CleanRedis deletes only keys matching RedisPrefix+"*" on Redis database 0.
func (s *Suite) CleanRedis() {
	if s.redisClient == nil || s.RedisPrefix == "" {
		return
	}
	err := s.redisClient.Do(s.Ctx,
		s.redisClient.B().Eval().Script(unlinkPrefixScript).Numkeys(0).Arg(s.RedisPrefix+"*").Build(),
	).Error()
	s.Require().NoError(err)
}

// SeededSuite is a Suite whose database is cloned from the pre-seeded, trigger-protected
// template (SeededDatabase). Seed rows are loaded once per template and remain intact across
// every test; attempting to UPDATE, DELETE, or TRUNCATE them fails immediately in Postgres.
type SeededSuite struct {
	Suite
}

// SetupSuite enables Seeded mode before delegating to Suite.SetupSuite.
func (s *SeededSuite) SetupSuite() {
	s.Seeded = true
	s.Suite.SetupSuite()
}

// Seed returns a fresh copy of the immutable baseline records pre-loaded in the database.
func (s *SeededSuite) Seed() SeedData {
	return DefaultSeed()
}

// ShardedSuite is a reusable testify suite with split global + shard ("here") and peer shard
// ("there") databases, each dirty-tracked and connection-capped for parallel execution.
type ShardedSuite struct {
	Suite

	Other         *store.Store
	GlobalDSN     string
	ShardDSN      string
	OtherShardDSN string
}

// SetupSuite clones isolated global, "here", and "there" shard databases and opens Store and
// Other with capped pools and separate Redis prefixes under RedisPrefix.
func (s *ShardedSuite) SetupSuite() {
	baseDSN := os.Getenv("ROUTER_POSTGRES_DSN")
	if baseDSN == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN not set")
	}
	s.ensureIdentity()
	s.Ctx = context.Background()
	s.Base = seedTimestamp

	globalDSN, shardDSNs, err := FreshShardedDatabases(
		s.Ctx,
		baseDSN,
		s.dbName+"_g",
		[]string{s.dbName + "_h", s.dbName + "_t"},
		true,
	)
	s.Require().NoError(err)
	s.GlobalDSN = globalDSN
	s.DSN = globalDSN
	s.ShardDSN = shardDSNs[0]
	s.OtherShardDSN = shardDSNs[1]

	openConns, lockConns := s.poolCaps()
	redisCfg := s.redisConfig()
	s.openRedisCleaner(redisCfg)

	shards := []string{"here", "there"}
	s.Store, err = store.OpenShards(store.Options{
		DSN:          s.GlobalDSN,
		ShardDSN:     s.ShardDSN,
		Shard:        "here",
		Shards:       shards,
		Redis:        redisCfg,
		MaxOpenConns: openConns,
		MaxLockConns: lockConns,
	})
	s.Require().NoError(err)

	otherRedis := redisCfg
	if otherRedis.KeyPrefix != "" {
		otherRedis.KeyPrefix += "other:"
	}
	s.Other, err = store.OpenShards(store.Options{
		DSN:          s.GlobalDSN,
		ShardDSN:     s.OtherShardDSN,
		Shard:        "there",
		Shards:       shards,
		Redis:        otherRedis,
		MaxOpenConns: openConns,
		MaxLockConns: lockConns,
	})
	s.Require().NoError(err)
}

// SetupTest cleans dirty tables on both shards (plus global) and unlinks Redis keys under
// RedisPrefix (covering both Store and Other).
func (s *ShardedSuite) SetupTest() {
	s.Require().NoError(Clean(s.Ctx, s.Store))
	s.Require().NoError(Clean(s.Ctx, s.Other))
	s.CleanRedis()
}

// TearDownSuite closes Other, then delegates to Suite.TearDownSuite.
func (s *ShardedSuite) TearDownSuite() {
	if s.Other != nil {
		s.Require().NoError(s.Other.Close())
		s.Other = nil
	}
	s.Suite.TearDownSuite()
}

func sanitizeName(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && b.String()[b.Len()-1] != '_' {
				b.WriteByte('_')
			}
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "suite"
	}
	// Keep plenty of headroom for "model_router_<name>_w<N>_g_test" within Postgres's 63-byte cap.
	if len(out) > 24 {
		h := fnv.New32a()
		_, _ = h.Write([]byte(raw))
		out = fmt.Sprintf("%s_%08x", strings.TrimRight(out[:15], "_"), h.Sum32())
	}
	return out
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("storetest: crypto/rand: %v", err))
	}
	return hex.EncodeToString(buf)
}
