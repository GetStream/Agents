package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestATLSClientThatAsksForKeyUpdatesAndReadsNothingLosesItsConnection: a TLS client with no credential that stops
// reading loses its connection after the send timeout, as one that stops reading a refusal does.
func TestATLSClientThatAsksForKeyUpdatesAndReadsNothingLosesItsConnection(t *testing.T) {
	dial, closed := serveBareProxyOnASocketFile(t, tlsPublicURL)
	raw := dial()
	keys := &lockedBuffer{}
	client := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS13, KeyLogWriter: keys})
	require.NoError(t, raw.SetDeadline(time.Now().Add(10*time.Second)))
	require.NoError(t, client.Handshake())
	sender := newRecordSender(t, raw, client.ConnectionState().CipherSuite, keys.String())
	header := "GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\nX-Pad: " + strings.Repeat("a", 4000)
	go func() {
		for i := range len(header) {
			for range 15 {
				if sender.keyUpdate() != nil {
					return
				}
			}
			if sender.send([]byte{header[i]}, recordApplicationData) != nil {
				return
			}
		}
	}()

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		require.Fail(t, "the server held a TLS connection whose client reads nothing")
	}
}

// TLS 1.3 record content types.
const (
	recordHandshake       = 22
	recordApplicationData = 23
)

// recordSender writes the TLS 1.3 records a test client sends. Only the AES-GCM suites are supported.
type recordSender struct {
	conn   net.Conn
	hash   func() hash.Hash
	keyLen int
	secret []byte
	aead   cipher.AEAD
	iv     []byte
	seq    uint64
}

// newRecordSender reads the client's traffic secret from keyLog.
func newRecordSender(t *testing.T, conn net.Conn, suite uint16, keyLog string) *recordSender {
	t.Helper()
	sender := &recordSender{conn: conn}
	switch suite {
	case tls.TLS_AES_128_GCM_SHA256:
		sender.hash, sender.keyLen = sha256.New, 16
	case tls.TLS_AES_256_GCM_SHA384:
		sender.hash, sender.keyLen = sha512.New384, 32
	default:
		t.Skipf("the test writes AES-GCM records alone, and the handshake chose suite %#x", suite)
	}
	for line := range strings.Lines(keyLog) {
		if fields := strings.Fields(line); len(fields) == 3 && fields[0] == "CLIENT_TRAFFIC_SECRET_0" {
			secret, err := hex.DecodeString(fields[2])
			require.NoError(t, err)
			sender.secret = secret
		}
	}
	require.NotNil(t, sender.secret, "the key log holds no client traffic secret")
	sender.rekey()
	return sender
}

// expandLabel is HKDF-Expand-Label (RFC 8446 section 7.1).
func (s *recordSender) expandLabel(secret []byte, label string, length int) []byte {
	full := "tls13 " + label
	info := append([]byte{byte(length >> 8), byte(length), byte(len(full))}, full...)
	out, err := hkdf.Expand(s.hash, secret, string(append(info, 0)), length)
	if err != nil {
		panic(err)
	}
	return out
}

// rekey derives the write key and IV from the traffic secret.
func (s *recordSender) rekey() {
	block, err := aes.NewCipher(s.expandLabel(s.secret, "key", s.keyLen))
	if err != nil {
		panic(err)
	}
	s.aead, err = cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	s.iv, s.seq = s.expandLabel(s.secret, "iv", 12), 0
}

// send writes content as one record of contentType.
func (s *recordSender) send(content []byte, contentType byte) error {
	inner := append(bytes.Clone(content), contentType)
	length := len(inner) + s.aead.Overhead()
	header := []byte{recordApplicationData, 3, 3, byte(length >> 8), byte(length)}
	nonce := bytes.Clone(s.iv)
	var seq [8]byte
	binary.BigEndian.PutUint64(seq[:], s.seq)
	for i := range seq {
		nonce[4+i] ^= seq[i]
	}
	s.seq++
	_, err := s.conn.Write(s.aead.Seal(bytes.Clone(header), nonce, inner, header))
	return err
}

// keyUpdate sends a key update message and moves to the next traffic secret.
func (s *recordSender) keyUpdate() error {
	if err := s.send([]byte{24, 0, 0, 1, 1}, recordHandshake); err != nil {
		return err
	}
	s.secret = s.expandLabel(s.secret, "traffic upd", len(s.secret))
	s.rekey()
	return nil
}
