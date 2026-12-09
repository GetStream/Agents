// Package geoiptest writes MaxMind databases for tests, so a test places addresses without
// the GeoLite2 files, which MaxMind's licence keeps out of the repository.
package geoiptest

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"testing"
	"time"
)

// Database is a MaxMind DB of the records given under IPv4 prefixes, in the format a
// GeoLite2 file is in (maxmind.github.io/MaxMind-DB): a search tree of 24-bit records, sixteen
// bytes of separator, the data section, and the metadata after its marker.
func Database(t testing.TB, kind string, records map[string]any) []byte {
	t.Helper()
	return Built(t, kind, time.Now(), records)
}

// Built is Database with the build date its metadata gives.
func Built(t testing.TB, kind string, built time.Time, records map[string]any) []byte {
	t.Helper()
	type pointer struct {
		node int // a node below this one, when above zero
		data int // where a record is in the data section, when at or above zero
	}
	empty := pointer{data: -1}
	nodes := [][2]pointer{{empty, empty}}
	var data []byte

	prefixes := make([]string, 0, len(records))
	for prefix := range records {
		prefixes = append(prefixes, prefix)
	}
	slices.Sort(prefixes)
	for _, written := range prefixes {
		prefix := netip.MustParsePrefix(written)
		address := prefix.Addr().As4()
		offset := len(data)
		data = append(data, encoded(t, records[written])...)
		node := 0
		for bit := range prefix.Bits() {
			side := (address[bit/8] >> (7 - bit%8)) & 1
			if bit == prefix.Bits()-1 {
				nodes[node][side] = pointer{data: offset}
				break
			}
			if nodes[node][side].node == 0 {
				nodes = append(nodes, [2]pointer{empty, empty})
				nodes[node][side] = pointer{node: len(nodes) - 1, data: -1}
			}
			node = nodes[node][side].node
		}
	}

	count := len(nodes)
	var file []byte
	for _, node := range nodes {
		for _, side := range node {
			value := count
			switch {
			case side.node > 0:
				value = side.node
			case side.data >= 0:
				value = count + 16 + side.data
			}
			file = append(file, byte(value>>16), byte(value>>8), byte(value))
		}
	}
	file = append(file, make([]byte, 16)...)
	file = append(file, data...)
	file = append(file, "\xab\xcd\xefMaxMind.com"...)
	file = append(file, encoded(t, map[string]any{
		"binary_format_major_version": uint16(2),
		"binary_format_minor_version": uint16(0),
		"build_epoch":                 uint32(built.Unix()),
		"database_type":               kind,
		"description":                 map[string]any{"en": kind + " for tests"},
		"ip_version":                  uint16(4),
		"languages":                   []any{"en"},
		"node_count":                  uint32(count),
		"record_size":                 uint16(24),
	})...)
	return file
}

// encoded is a value in the MaxMind DB data format: the strings, unsigned integers, maps and
// arrays a GeoLite2 record is made of.
func encoded(t testing.TB, value any) []byte {
	t.Helper()
	switch typed := value.(type) {
	case string:
		return append(control(t, 2, len(typed)), typed...)
	case uint16:
		return unsigned(t, 5, uint64(typed))
	case uint32:
		return unsigned(t, 6, uint64(typed))
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		out := control(t, 7, len(typed))
		for _, key := range keys {
			out = append(out, encoded(t, key)...)
			out = append(out, encoded(t, typed[key])...)
		}
		return out
	case []any:
		out := control(t, 11, len(typed))
		for _, element := range typed {
			out = append(out, encoded(t, element)...)
		}
		return out
	default:
		t.Fatalf("no encoding for %T", value)
		return nil
	}
}

// unsigned is an unsigned integer of the type given, in as few big-endian bytes as hold it.
func unsigned(t testing.TB, kind int, value uint64) []byte {
	var full [8]byte
	binary.BigEndian.PutUint64(full[:], value)
	trimmed := full[:]
	for len(trimmed) > 0 && trimmed[0] == 0 {
		trimmed = trimmed[1:]
	}
	return append(control(t, kind, len(trimmed)), trimmed...)
}

// control is a field's control byte: its type in the top three bits, or zero and the type
// less seven in the next byte for a type above seven, and its size, with one more byte for a
// size from 29 to 284.
func control(t testing.TB, kind, size int) []byte {
	t.Helper()
	if size > 284 {
		t.Fatalf("size %d needs more than one extra byte", size)
	}
	sizeBits, extra := size, []byte(nil)
	if size >= 29 {
		sizeBits, extra = 29, []byte{byte(size - 29)}
	}
	out := []byte{byte(kind<<5 | sizeBits)}
	if kind > 7 {
		out = []byte{byte(sizeBits), byte(kind - 7)}
	}
	return append(out, extra...)
}
