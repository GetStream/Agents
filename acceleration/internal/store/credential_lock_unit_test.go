package store

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentialLockKeyMatchesReferenceVectors(t *testing.T) {
	require.Equal(t, int64(5805342607546319615), credentialLockKey(credentialLockNamespace, "acme-app", "slack"))
	require.Equal(t, int64(-8778148938630731212), credentialLockKey(oauthClientLockNamespace, "acme-app", "slack"))
	require.Equal(t, int64(-2618509720984923182), credentialLockKey(providerAppLockNamespace, "acme-app", "slack"))
	require.Equal(t, int64(-6049925507925544827), credentialLockKey(settleLockNamespace, "acme-app", "slack"))
}

func TestCredentialLockKeySeparatesNamespaces(t *testing.T) {
	namespaces := []int32{
		credentialLockNamespace,
		oauthClientLockNamespace,
		providerAppLockNamespace,
		settleLockNamespace,
	}
	seen := make(map[int64]int32, len(namespaces))
	for _, ns := range namespaces {
		key := credentialLockKey(ns, "acme-app", "slack")
		prev, dup := seen[key]
		require.False(t, dup, "namespace %d collided with %d", ns, prev)
		seen[key] = ns
	}
}

func TestCredentialLockKeyFramesBoundariesAndNULBytes(t *testing.T) {
	require.NotEqual(t, credentialLockKey(credentialLockNamespace, "a", "bc"), credentialLockKey(credentialLockNamespace, "ab", "c"))
	require.NotEqual(t, credentialLockKey(credentialLockNamespace, "a\x00b", "c"), credentialLockKey(credentialLockNamespace, "a", "b\x00c"))
	require.NotEqual(t, credentialLockKey(credentialLockNamespace, "", "a"), credentialLockKey(credentialLockNamespace, "a", ""))
	require.NotEqual(t, credentialLockKey(credentialLockNamespace, "a", "b"), credentialLockKey(credentialLockNamespace, "b", "a"))
}

func TestCredentialLockKeySeparatesFormer32BitCollision(t *testing.T) {
	const (
		customerA, idA = "tenant-0", "conn-13586"
		customerB, idB = "tenant-1", "conn-18767"
	)
	oldA := sha256.Sum256([]byte(customerA + "\x00" + idA))
	oldB := sha256.Sum256([]byte(customerB + "\x00" + idB))
	require.Equal(t, uint32(0xb76be911), binary.BigEndian.Uint32(oldA[:4]))
	require.Equal(t, binary.BigEndian.Uint32(oldA[:4]), binary.BigEndian.Uint32(oldB[:4]))

	keyA := credentialLockKey(credentialLockNamespace, customerA, idA)
	keyB := credentialLockKey(credentialLockNamespace, customerB, idB)
	require.Equal(t, int64(-5337994088685487331), keyA)
	require.Equal(t, int64(1875696582380895511), keyB)
	require.NotEqual(t, keyA, keyB)
	require.NotEqual(t, int64(int32(keyA)), keyA)
}
