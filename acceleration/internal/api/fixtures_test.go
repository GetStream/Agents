//go:build integration

package api

import "sync"

// fixture is data loaded once and shared by every test that requires it. Tests read it and
// never change it: opening a session in the fixture's app is fine, renaming the app is not.
type fixture struct {
	testApp
	// userID is an end user of the app.
	userID string
}

// fixtureLoaders are the fixtures there are, by name.
var fixtureLoaders = map[string]func(testData) fixture{
	// standard is an organization, an app with an API key, and a user of the app.
	"standard": func(data testData) fixture {
		return fixture{testApp: data.createApp(), userID: data.suite.utils.uuid()}
	},
}

// loadedFixtures holds every fixture a test has required, for the rest of the run, by the
// database it is in: a suite with a database of its own does not see the shared one's rows.
var loadedFixtures = struct {
	sync.Mutex
	byName map[fixtureKey]fixture
}{byName: map[fixtureKey]fixture{}}

type fixtureKey struct{ database, name string }

// requireFixture returns the fixture called name, loading it if no test in the suite's
// database has yet.
func (s *RouterSuite) requireFixture(name string) fixture {
	loadedFixtures.Lock()
	defer loadedFixtures.Unlock()
	key := fixtureKey{s.database, name}
	if loaded, ok := loadedFixtures.byName[key]; ok {
		return loaded
	}
	load, ok := fixtureLoaders[name]
	s.Require().True(ok, "there is no fixture called %q", name)
	loaded := load(s.data)
	loadedFixtures.byName[key] = loaded
	return loaded
}

// forgetFixtures lets go of the fixtures loaded in database, which was made again without them:
// a suite run a second time (go test -count) remakes its own.
func forgetFixtures(database string) {
	loadedFixtures.Lock()
	defer loadedFixtures.Unlock()
	for key := range loadedFixtures.byName {
		if key.database == database {
			delete(loadedFixtures.byName, key)
		}
	}
}
