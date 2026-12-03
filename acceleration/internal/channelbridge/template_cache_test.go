package channelbridge

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
)

// TemplateCacheSuite is how long and how many templates the bridge keeps. Reading through it
// end to end is WhatsAppChannelSuite's in internal/api.
type TemplateCacheSuite struct {
	suite.Suite
}

func TestTemplateCacheSuite(t *testing.T) {
	suite.Run(t, new(TemplateCacheSuite))
}

var approvedTemplate = whatsapptemplate.Template{Name: "order_update", Language: "en_US", Status: "APPROVED"}

func cacheKey(connection string) templateKey {
	return templateKey{connection: core.ConnectionRef{CustomerID: "customer-a", ConnectionID: connection}, waba: "waba-1",
		name: approvedTemplate.Name, language: approvedTemplate.Language}
}

// A template is used until templateTTL has passed since it was read, and read again after.
// Defect caught: an entry that never expires, so a template edited on Meta is never read again.
func (s *TemplateCacheSuite) TestATemplateIsKeptForTheTTL() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		cache.put(cacheKey("c1"), approvedTemplate)

		time.Sleep(templateTTL - time.Second)
		kept, found := cache.get(cacheKey("c1"))
		s.True(found)
		s.Equal(approvedTemplate, kept)

		time.Sleep(time.Second)
		_, found = cache.get(cacheKey("c1"))
		s.False(found, "at templateTTL the template is read again")
		s.Empty(cache.entries, "the entry past its time is dropped")
	})
}

// Another connection, another customer or another WABA does not get a template the first one
// read. Defect caught: a key without the connection, so one customer's line is answered with
// another's template without Meta checking its token.
func (s *TemplateCacheSuite) TestATemplateIsKeptForItsConnectionOnly() {
	cache := newTemplateCache()
	cache.put(cacheKey("c1"), approvedTemplate)

	otherCustomer := cacheKey("c1")
	otherCustomer.connection.CustomerID = "customer-b"
	otherWABA := cacheKey("c1")
	otherWABA.waba = "waba-2"
	for _, key := range []templateKey{cacheKey("c2"), otherCustomer, otherWABA} {
		_, found := cache.get(key)
		s.False(found, "%+v", key)
	}
}

// A template Meta does not send now is not kept, so the next call reads its status again.
// Defect caught: a paused template kept for the TTL after Meta approved it again.
func (s *TemplateCacheSuite) TestATemplateThatIsNotApprovedIsNotKept() {
	cache := newTemplateCache()
	paused := approvedTemplate
	paused.Status = "PAUSED"

	cache.put(cacheKey("c1"), paused)

	_, found := cache.get(cacheKey("c1"))
	s.False(found)
}

// A dropped template is read again. Defect caught: drop leaving the entry, so a template Meta
// refused is sent from the cache again.
func (s *TemplateCacheSuite) TestADroppedTemplateIsReadAgain() {
	cache := newTemplateCache()
	cache.put(cacheKey("c1"), approvedTemplate)
	cache.put(cacheKey("c2"), approvedTemplate)

	cache.drop(cacheKey("c1"))

	_, found := cache.get(cacheKey("c1"))
	s.False(found)
	_, found = cache.get(cacheKey("c2"))
	s.True(found, "only the dropped template is forgotten")
}

// A full cache holds maxCachedTemplates and still keeps the newest template. Defect caught: a
// cache that grows with every connection the router serves.
func (s *TemplateCacheSuite) TestAFullCacheStaysAtItsBound() {
	cache := newTemplateCache()
	for i := range maxCachedTemplates {
		cache.put(cacheKey(strconv.Itoa(i)), approvedTemplate)
	}

	cache.put(cacheKey("newest"), approvedTemplate)
	cache.put(cacheKey("1"), approvedTemplate)

	s.Len(cache.entries, maxCachedTemplates)
	_, found := cache.get(cacheKey("newest"))
	s.True(found)
}

// A full cache drops the templates past their time before any other. Defect caught: a template
// read a second ago dropped while expired ones stay.
func (s *TemplateCacheSuite) TestAFullCacheDropsExpiredTemplatesFirst() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		for i := range maxCachedTemplates / 2 {
			cache.put(cacheKey("old-"+strconv.Itoa(i)), approvedTemplate)
		}
		time.Sleep(templateTTL)
		for i := range maxCachedTemplates / 2 {
			cache.put(cacheKey("fresh-"+strconv.Itoa(i)), approvedTemplate)
		}

		cache.put(cacheKey("newest"), approvedTemplate)

		s.Len(cache.entries, maxCachedTemplates/2+1)
		for i := range maxCachedTemplates / 2 {
			_, found := cache.get(cacheKey("fresh-" + strconv.Itoa(i)))
			s.Require().True(found, "fresh-%d", i)
		}
	})
}
