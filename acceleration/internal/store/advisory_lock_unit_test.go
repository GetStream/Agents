package store

import (
	"crypto/sha256"
	"encoding/binary"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdvisoryLockKeyMatchesReferenceVectors(t *testing.T) {
	require.Equal(t, int64(-1176950198639393647), AdvisoryLockKey(0))
	require.Equal(t, int64(1424322149833354756), AdvisoryLockKey(0, "router.migrate"))
	require.Equal(t, int64(795438646132760815), AdvisoryLockKey(0, "usage.migrate"))
	require.Equal(t, int64(3654278481020313889), AdvisoryLockKey(0, "usage tiers"))
	require.Equal(t, int64(-836926140181691757), AdvisoryLockKey(0, "router.prices"))
	require.Equal(t, int64(-7947879089244964659), AdvisoryLockKey(0, "router.cost_anomaly"))
	require.Equal(t, int64(4340974675824794537), AdvisoryLockKey(0, "router.usage.ship"))
	require.Equal(t, int64(-8039068416112091333), AdvisoryLockKey(0, "acme-app", "slack"))
	require.Equal(t, int64(-1855621672538798801), AdvisoryLockKey(833, "acme-app", "slack"))
	require.Equal(t, int64(-3068226292723436109), AdvisoryLockKey(-1, "a"))
}

func TestAdvisoryLockKeyUsesBigEndianSHA256Layout(t *testing.T) {
	var buf []byte
	buf = append(buf, "accelerate:advisory-lock-64:v1\x00"...)
	buf = binary.BigEndian.AppendUint64(buf, uint64(0x0102030405060708))
	buf = binary.BigEndian.AppendUint64(buf, 2)
	buf = append(buf, "ab"...)
	buf = binary.BigEndian.AppendUint64(buf, 1)
	buf = append(buf, 'c')
	sum := sha256.Sum256(buf)
	want := int64(binary.BigEndian.Uint64(sum[:8]))

	require.Equal(t, want, AdvisoryLockKey(0x0102030405060708, "ab", "c"))
}

func TestAdvisoryLockKeySeparatesSeedsAndDomains(t *testing.T) {
	require.NotEqual(t, AdvisoryLockKey(0, "acme-app", "slack"), AdvisoryLockKey(833, "acme-app", "slack"))
	require.NotEqual(t, AdvisoryLockKey(0, "acme-app", "slack"), AdvisoryLockKey(1, "acme-app", "slack"))
	require.NotEqual(t, AdvisoryLockKey(0, "a"), AdvisoryLockKey(-1, "a"))

	cred := credentialLockKey(0, "acme-app", "slack")
	packedCred := int64(uint32(cred.classID))<<32 | int64(uint32(cred.objID))
	require.NotEqual(t, packedCred, AdvisoryLockKey(0, "acme-app", "slack"))
}

func TestAdvisoryLockKeyFramesPartBoundaries(t *testing.T) {
	require.NotEqual(t, AdvisoryLockKey(0, "a", "bc"), AdvisoryLockKey(0, "ab", "c"))
	require.NotEqual(t, AdvisoryLockKey(0, "a\x00b", "c"), AdvisoryLockKey(0, "a", "b\x00c"))
	require.NotEqual(t, AdvisoryLockKey(0, "", "a"), AdvisoryLockKey(0, "a", ""))
	require.NotEqual(t, AdvisoryLockKey(0, "a", "b"), AdvisoryLockKey(0, "b", "a"))
	require.NotEqual(t, AdvisoryLockKey(0, "a"), AdvisoryLockKey(0, "a", ""))
	require.NotEqual(t, AdvisoryLockKey(0), AdvisoryLockKey(0, ""))
}

func TestCleanupSQLUsesCurrentRouterMigrateLockKey(t *testing.T) {
	raw, err := os.ReadFile("../../migrations/squash/cleanup.sql")
	require.NoError(t, err)
	sqlText := string(raw)

	want := "PERFORM pg_advisory_xact_lock(" + strconv.FormatInt(AdvisoryLockKey(0, "router.migrate"), 10) + "::bigint);"
	require.Contains(t, sqlText, want)
	require.NotContains(t, sqlText, "hashtext")
}
