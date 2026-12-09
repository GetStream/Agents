package geoip

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/geoip/geoiptest"
)

type GeoIPSuite struct {
	suite.Suite
	located   *Locator
	published int
}

func TestGeoIPSuite(t *testing.T) {
	suite.Run(t, new(GeoIPSuite))
}

func (s *GeoIPSuite) SetupTest() {
	city := geoiptest.Database(s.T(), "GeoLite2-City", map[string]any{
		"81.2.69.0/24": map[string]any{
			"city":         map[string]any{"names": map[string]any{"en": "London"}},
			"country":      map[string]any{"iso_code": "GB"},
			"subdivisions": []any{map[string]any{"iso_code": "ENG"}},
		},
		"3.80.0.0/12": map[string]any{
			"country":      map[string]any{"iso_code": "US"},
			"subdivisions": []any{map[string]any{"iso_code": "VA"}},
		},
	})
	asn := geoiptest.Database(s.T(), "GeoLite2-ASN", map[string]any{
		"3.80.0.0/12": map[string]any{
			"autonomous_system_number":       uint32(14618),
			"autonomous_system_organization": "AMAZON-AES",
		},
		"81.2.69.0/24": map[string]any{
			"autonomous_system_number":       uint32(20712),
			"autonomous_system_organization": "Andrews & Arnold Ltd",
		},
	})
	located, err := FromBytes(city, asn)
	s.Require().NoError(err)
	s.located = located
}

func (s *GeoIPSuite) TearDownTest() {
	s.NoError(s.located.Close())
}

func (s *GeoIPSuite) TestAnAddressIsPlacedByBothDatabases() {
	place, err := s.located.Locate("81.2.69.142")
	s.Require().NoError(err)
	s.Equal(Place{Country: "GB", Region: "ENG", City: "London", ASN: 20712, ASOrg: "Andrews & Arnold Ltd"}, place)
}

func (s *GeoIPSuite) TestANetworkACloudAnnouncesNamesTheCloud() {
	place, err := s.located.Locate("3.84.1.2")
	s.Require().NoError(err)
	s.Equal(Place{Country: "US", Region: "VA", ASN: 14618, ASOrg: "AMAZON-AES", Cloud: "AWS"}, place)
}

func (s *GeoIPSuite) TestAnAddressTheDatabasesDoNotHoldHasNoPlace() {
	place, err := s.located.Locate("9.9.9.9")
	s.Require().NoError(err)
	s.Zero(place)
}

func (s *GeoIPSuite) TestAnAddressNotOnTheInternetIsNotLookedUp() {
	for _, address := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.1", "::1", "fe80::1"} {
		place, err := s.located.Locate(address)
		s.NoError(err, address)
		s.Zero(place, address)
	}
}

func (s *GeoIPSuite) TestAMappedAddressIsReadAsItsIPv4Self() {
	place, err := s.located.Locate("::ffff:81.2.69.142")
	s.Require().NoError(err)
	s.Equal("GB", place.Country)
}

func (s *GeoIPSuite) TestSomethingThatIsNotAnAddressIsRefused() {
	place, err := s.located.Locate("not-an-address")
	s.Error(err)
	s.Zero(place)
}

func (s *GeoIPSuite) TestNoDatabaseLocatesNothing() {
	none, err := Start(Options{})
	s.Require().NoError(err)
	s.Nil(none)
	place, err := none.Locate("81.2.69.142")
	s.NoError(err)
	s.Zero(place)
	s.NoError(none.Close())
}

func (s *GeoIPSuite) TestASourceThatNamesNoDatabaseObjectIsAnError() {
	for _, name := range []string{"gs://launch-bucket/", "nosuch://launch-bucket/GeoLite2-City.mmdb"} {
		_, err := Start(Options{CityDB: name})
		s.Error(err, name)
	}
}

func (s *GeoIPSuite) TestADatabaseIsReadFromAPathOrAnObjectURLAndReplacedByANewerCopy() {
	for _, named := range []func(file string) string{
		func(file string) string { return file },
		func(file string) string { return "file://" + file },
	} {
		file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
		s.publish(file, cityOf("London"))
		located, logged := s.start(named(file))
		s.Equal("London", s.cityOf(located))

		s.publish(file, cityOf("Paris"))
		located.refresh()
		s.Equal("Paris", s.cityOf(located), named(file))
		s.Equal(2, strings.Count(logged.String(), "loaded the geoip database"))
		s.NoError(located.Close())
	}
}

func (s *GeoIPSuite) TestAnUnchangedCopyIsNotReadAgain() {
	file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
	s.publish(file, cityOf("London"))
	located, logged := s.start(file)
	located.refresh()
	located.refresh()
	s.Equal(1, strings.Count(logged.String(), "loaded the geoip database"))
	s.NoError(located.Close())
}

func (s *GeoIPSuite) TestADatabaseThatIsNotThereYetIsLoadedOnceItIs() {
	file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
	located, logged := s.start(file)
	s.Contains(logged.String(), "level=WARN msg=\"could not read the geoip database\"")
	s.Empty(s.cityOf(located))

	s.publish(file, cityOf("London"))
	located.refresh()
	s.Equal("London", s.cityOf(located))
	s.NoError(located.Close())
}

func (s *GeoIPSuite) TestACopyThatIsNotADatabaseKeepsTheOneLoaded() {
	file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
	s.publish(file, cityOf("London"))
	located, logged := s.start(file)

	s.publish(file, func(testing.TB) []byte { return []byte("<html>rate limited</html>") })
	located.refresh()
	s.Equal("London", s.cityOf(located))
	s.Contains(logged.String(), "level=INFO msg=\"could not read the geoip database\"")
	s.NoError(located.Close())
}

func (s *GeoIPSuite) TestAStaleDatabaseIsReportedOnEveryRefresh() {
	file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
	s.publish(file, func(t testing.TB) []byte {
		return geoiptest.Built(t, "GeoLite2-City", time.Now().Add(-40*24*time.Hour), londonRecords("London"))
	})
	located, logged := s.start(file)
	located.refresh()
	s.Equal(2, strings.Count(logged.String(), "more than 30 days old"))
	s.Equal("London", s.cityOf(located))
	s.NoError(located.Close())
}

func (s *GeoIPSuite) TestANewerCopyIsPickedUpWithoutBeingAsked() {
	file := filepath.Join(s.T().TempDir(), "GeoLite2-City.mmdb")
	s.publish(file, cityOf("London"))
	located, err := Start(Options{CityDB: file, Refresh: 10 * time.Millisecond})
	s.Require().NoError(err)
	s.publish(file, cityOf("Paris"))
	s.Eventually(func() bool { return s.cityOf(located) == "Paris" }, 5*time.Second, 10*time.Millisecond)
	s.NoError(located.Close())
	s.Equal("Paris", s.cityOf(located), "a closed locator still answers")
}

// start is a locator of the city database at name that refreshes only when a test says so.
func (s *GeoIPSuite) start(name string) (*Locator, *lines) {
	logged := &lines{}
	located, err := Start(Options{CityDB: name, Refresh: time.Hour, Logger: slog.New(slog.NewTextHandler(logged, nil))})
	s.Require().NoError(err)
	return located, logged
}

// publish writes a copy to file, a second later than the last as far as its time says, as a
// refresh job replacing it would.
func (s *GeoIPSuite) publish(file string, content func(testing.TB) []byte) {
	s.Require().NoError(os.WriteFile(file, content(s.T()), 0o600))
	s.published++
	at := time.Now().Add(time.Duration(s.published) * time.Second)
	s.Require().NoError(os.Chtimes(file, at, at))
}

func (s *GeoIPSuite) cityOf(located *Locator) string {
	place, err := located.Locate("81.2.69.142")
	s.Require().NoError(err)
	return place.City
}

func cityOf(name string) func(testing.TB) []byte {
	return func(t testing.TB) []byte { return geoiptest.Database(t, "GeoLite2-City", londonRecords(name)) }
}

func londonRecords(city string) map[string]any {
	return map[string]any{"81.2.69.0/24": map[string]any{
		"city":    map[string]any{"names": map[string]any{"en": city}},
		"country": map[string]any{"iso_code": "GB"},
	}}
}

// lines is a log a refresh may write to while a test reads it.
type lines struct {
	mu      sync.Mutex
	written bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.written.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.written.String()
}
