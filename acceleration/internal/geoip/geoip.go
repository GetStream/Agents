// Package geoip says where an address is from MaxMind-format databases: a city database
// (GeoLite2-City, or any with the same records) for the country, region and city, and an ASN
// database (GeoLite2-ASN) for the network that announces it.
//
// It answers on the request path from memory, so a lookup never reaches the network: what a
// database does not hold is left empty rather than looked up elsewhere (internal/locate is
// that, for reports). The databases themselves are read from a file or a bucket object and
// read again when it changes (Options.Refresh), so a router that runs for weeks keeps the
// copy the refresh job last published: MaxMind republishes GeoLite2 twice a week, and its
// licence wants a copy no older than 30 days.
package geoip

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oschwald/maxminddb-golang"
	gcblob "gocloud.dev/blob"
	_ "gocloud.dev/blob/fileblob"
	_ "gocloud.dev/blob/gcsblob"
	_ "gocloud.dev/blob/s3blob"

	"github.com/GetStream/Vision-Agents/acceleration/internal/locate"
)

// DefaultRefresh is how often a database is checked for a newer copy when Options.Refresh is
// zero. The check is a stat or an object's attributes; the database is read only when it
// changed.
const DefaultRefresh = 6 * time.Hour

// StaleAfter is how old a database's build may be before every load says so: the GeoLite2
// licence asks for a copy updated within 30 days of each release, so a copy this old means the
// job that publishes it stopped.
const StaleAfter = 30 * 24 * time.Hour

// readTimeout bounds one check and read of a database, which is tens of megabytes.
const readTimeout = 2 * time.Minute

// Place is where an address is and who announces it. Every field is empty for an address
// the databases do not hold, and for one that is not on the internet (loopback, private).
type Place struct {
	// Country is the ISO 3166-1 code, such as "NL".
	Country string
	// Region is the first subdivision's ISO code, such as "NH", and City the city's English
	// name.
	Region string
	City   string
	// ASN is the autonomous system announcing the address, and ASOrg its name, such as
	// "AMAZON-02".
	ASN   uint32
	ASOrg string
	// Cloud is the cloud or hosting provider ASOrg names (locate.CloudOfNetwork), empty for
	// a network that is none of them.
	Cloud string
}

// Options names the databases and how they are kept current.
type Options struct {
	// CityDB and ASNDB are each a path or an object URL (gs://bucket/geoip/GeoLite2-City.mmdb,
	// s3://..., file:///...), either of which may be empty.
	CityDB, ASNDB string
	// Refresh is how often each is checked for a newer copy (DefaultRefresh when zero).
	Refresh time.Duration
	// Logger says what was loaded, how old it is, and what could not be read.
	Logger *slog.Logger
}

// Locator places addresses with the databases it last read. A nil Locator, which is what
// Start returns when no database is named, locates nothing.
type Locator struct {
	city, asn *database
	stop      chan struct{}
	stopped   sync.WaitGroup
	closeOnce sync.Once
}

// database is one of the two, the reader it last loaded and where that came from.
type database struct {
	kind   string
	source source
	logger *slog.Logger
	// reader is swapped whole when a newer copy is read. A reader it replaced is never closed:
	// a lookup may still hold it, and closing one empties it under that lookup. It holds no
	// file, so the collector frees it.
	reader atomic.Pointer[maxminddb.Reader]
	// version is what the copy loaded was told apart by (an ETag, or a time and size).
	// Touched by load alone, which only Start and the refresh loop call, one at a time.
	version string
}

// Start reads the databases and keeps them current until Close. With both empty it returns
// nil: a deployment that names none records addresses without places. A source it cannot
// parse is an error; one it cannot read yet is not, since an address without a place is
// better than a router that will not start: it is logged and tried again on each refresh.
func Start(options Options) (*Locator, error) {
	if options.CityDB == "" && options.ASNDB == "" {
		return nil, nil
	}
	if options.Refresh <= 0 {
		options.Refresh = DefaultRefresh
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.DiscardHandler)
	}
	located := &Locator{stop: make(chan struct{})}
	for _, named := range []struct {
		kind, name string
		into       **database
	}{{"city", options.CityDB, &located.city}, {"ASN", options.ASNDB, &located.asn}} {
		if named.name == "" {
			continue
		}
		parsed, err := sourceOf(named.name)
		if err != nil {
			located.closeSources()
			return nil, fmt.Errorf("geoip: the %s database %s: %w", named.kind, named.name, err)
		}
		*named.into = &database{kind: named.kind, source: parsed, logger: options.Logger}
	}
	located.refresh()
	located.stopped.Add(1)
	go located.keepCurrent(options.Refresh)
	return located, nil
}

// FromBytes is a Locator of databases already in memory, either of which may be nil, that
// never refreshes.
func FromBytes(city, asn []byte) (*Locator, error) {
	located := &Locator{}
	for _, given := range []struct {
		kind    string
		content []byte
		into    **database
	}{{"city", city, &located.city}, {"ASN", asn, &located.asn}} {
		if given.content == nil {
			continue
		}
		reader, err := maxminddb.FromBytes(given.content)
		if err != nil {
			return nil, fmt.Errorf("geoip: reading the %s database: %w", given.kind, err)
		}
		held := &database{kind: given.kind}
		held.reader.Store(reader)
		*given.into = held
	}
	return located, nil
}

// keepCurrent checks the databases every interval until Close.
func (l *Locator) keepCurrent(every time.Duration) {
	defer l.stopped.Done()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-l.stop:
			return
		case <-ticker.C:
			l.refresh()
		}
	}
}

// refresh reads each database whose copy changed since it was last read.
func (l *Locator) refresh() {
	for _, held := range []*database{l.city, l.asn} {
		if held == nil || held.source == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		err := held.load(ctx)
		cancel()
		if err != nil {
			level := slog.LevelWarn
			if held.reader.Load() != nil {
				// The copy it has keeps answering; the next refresh tries again.
				level = slog.LevelInfo
			}
			held.logger.Log(context.Background(), level, "could not read the geoip database",
				"database", held.kind, "source", held.source.String(), "error", err)
		}
	}
}

// load reads the database when its copy changed, and swaps it in once it parses.
func (d *database) load(ctx context.Context) error {
	version, err := d.source.version(ctx)
	if err != nil {
		return err
	}
	if version == d.version && d.reader.Load() != nil {
		d.warnIfStale(d.reader.Load())
		return nil
	}
	content, err := d.source.read(ctx)
	if err != nil {
		return err
	}
	reader, err := maxminddb.FromBytes(content)
	if err != nil {
		return fmt.Errorf("not a MaxMind database: %w", err)
	}
	d.reader.Store(reader)
	d.version = version
	d.logger.Info("loaded the geoip database", "database", d.kind, "edition", reader.Metadata.DatabaseType,
		"built", builtAt(reader).Format(time.DateOnly), "source", d.source.String(), "bytes", len(content))
	d.warnIfStale(reader)
	return nil
}

// warnIfStale says, on every refresh, that the copy is older than StaleAfter.
func (d *database) warnIfStale(reader *maxminddb.Reader) {
	if age := time.Since(builtAt(reader)); age > StaleAfter {
		d.logger.Warn("the geoip database is more than 30 days old: is the job that publishes it still running?",
			"database", d.kind, "source", d.source.String(), "built", builtAt(reader).Format(time.DateOnly),
			"age_days", int(age.Hours()/24))
	}
}

func builtAt(reader *maxminddb.Reader) time.Time {
	return time.Unix(int64(reader.Metadata.BuildEpoch), 0).UTC()
}

// cityRecord is the part of a GeoLite2-City record a Place is made of.
type cityRecord struct {
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Country struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		ISOCode string `maxminddb:"iso_code"`
	} `maxminddb:"subdivisions"`
}

// asnRecord is a GeoLite2-ASN record.
type asnRecord struct {
	Number       uint32 `maxminddb:"autonomous_system_number"`
	Organization string `maxminddb:"autonomous_system_organization"`
}

// Locate says where the address is. An address it cannot read, or one no database holds,
// comes back as the zero Place with the reason: a record is still written without a place.
func (l *Locator) Locate(address string) (Place, error) {
	if l == nil || address == "" {
		return Place{}, nil
	}
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return Place{}, fmt.Errorf("geoip: %q is not an address: %w", address, err)
	}
	parsed = parsed.Unmap()
	if !parsed.IsGlobalUnicast() || parsed.IsPrivate() {
		return Place{}, nil
	}
	ip := net.IP(parsed.AsSlice())

	var place Place
	var failed []error
	if reader := l.city.current(); reader != nil {
		var record cityRecord
		if err := reader.Lookup(ip, &record); err != nil {
			failed = append(failed, fmt.Errorf("geoip: city of %s: %w", address, err))
		}
		place.Country = record.Country.ISOCode
		place.City = record.City.Names["en"]
		if len(record.Subdivisions) > 0 {
			place.Region = record.Subdivisions[0].ISOCode
		}
	}
	if reader := l.asn.current(); reader != nil {
		var record asnRecord
		if err := reader.Lookup(ip, &record); err != nil {
			failed = append(failed, fmt.Errorf("geoip: network of %s: %w", address, err))
		}
		place.ASN, place.ASOrg = record.Number, record.Organization
		place.Cloud = locate.CloudOfNetwork(record.Organization)
	}
	return place, errors.Join(failed...)
}

func (d *database) current() *maxminddb.Reader {
	if d == nil {
		return nil
	}
	return d.reader.Load()
}

// Close stops refreshing. Locate keeps answering from the copies already read.
func (l *Locator) Close() error {
	if l == nil {
		return nil
	}
	l.closeOnce.Do(func() {
		if l.stop != nil {
			close(l.stop)
			l.stopped.Wait()
		}
		l.closeSources()
	})
	return nil
}

func (l *Locator) closeSources() {
	for _, held := range []*database{l.city, l.asn} {
		if held != nil && held.source != nil {
			_ = held.source.close()
		}
	}
}

// source is where a database is read from: a file, or an object in a bucket.
type source interface {
	// version tells one copy from the next without reading it.
	version(ctx context.Context) (string, error)
	read(ctx context.Context) ([]byte, error)
	close() error
	String() string
}

// sourceOf is the source a path or an object URL names.
func sourceOf(name string) (source, error) {
	if !strings.Contains(name, "://") {
		return fileSource(name), nil
	}
	parsed, err := url.Parse(name)
	if err != nil {
		return nil, err
	}
	key := strings.TrimPrefix(parsed.Path, "/")
	if key == "" || strings.HasSuffix(key, "/") {
		return nil, errors.New("names a bucket, not the database object in it")
	}
	bucketURL := *parsed
	bucketURL.Path = ""
	if parsed.Scheme == "file" {
		// A file:// bucket is the directory, and the key the name in it.
		bucketURL.Path = path.Dir(parsed.Path)
		key = path.Base(parsed.Path)
	}
	bucket, err := gcblob.OpenBucket(context.Background(), bucketURL.String())
	if err != nil {
		return nil, err
	}
	return &objectSource{bucket: bucket, key: key, name: name}, nil
}

type fileSource string

func (f fileSource) version(context.Context) (string, error) {
	info, err := os.Stat(string(f))
	if err != nil {
		return "", err
	}
	return info.ModTime().UTC().Format(time.RFC3339Nano) + "/" + strconv.FormatInt(info.Size(), 10), nil
}

func (f fileSource) read(context.Context) ([]byte, error) { return os.ReadFile(string(f)) }
func (f fileSource) close() error                         { return nil }
func (f fileSource) String() string                       { return string(f) }

type objectSource struct {
	bucket *gcblob.Bucket
	key    string
	name   string
}

func (o *objectSource) version(ctx context.Context) (string, error) {
	attributes, err := o.bucket.Attributes(ctx, o.key)
	if err != nil {
		return "", err
	}
	if attributes.ETag != "" {
		return attributes.ETag, nil
	}
	return attributes.ModTime.UTC().Format(time.RFC3339Nano) + "/" + strconv.FormatInt(attributes.Size, 10), nil
}

func (o *objectSource) read(ctx context.Context) ([]byte, error) { return o.bucket.ReadAll(ctx, o.key) }
func (o *objectSource) close() error                             { return o.bucket.Close() }
func (o *objectSource) String() string                           { return o.name }
