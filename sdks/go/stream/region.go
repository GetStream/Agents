package stream

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/GetStream/Vision-Agents/sdks/go/acceleration"
)

const (
	// RegionURLHeader is where a router refused for the wrong region names the one that serves
	// the app.
	RegionURLHeader = "Stream-Region-URL"
	// WrongRegionCode is the error code of that refusal, a 403.
	WrongRegionCode = "wrong_region"
)

const (
	httpsPrefix = "https://"
	// regionLabel starts the host name of a region, as in accelerate-us-east4.
	regionLabel = "accelerate-"
)

// maxRefusal is how much of a 403 is read to find its code. The router's error envelope is a
// few hundred bytes, so we never need more.
const maxRefusal = 64 << 10

// regionRoute is the regional router a backend was sent to, shared by every copy of it so that
// a client and the clients made from it all talk to the same host.
type regionRoute struct {
	mu  sync.Mutex
	url string
}

// current is the router to talk to: the one this backend was sent to, else fallback. A nil
// route belongs to a backend that was never resolved, so it has not been sent anywhere.
func (r *regionRoute) current(fallback string) string {
	if r == nil {
		return fallback
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.url == "" {
		return fallback
	}
	return r.url
}

func (r *regionRoute) keep(url string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.url = url
}

// regionFollower sends a request again, once, to the router a 403 wrong_region names, and
// sends every later request there.
//
// A strict-region app is refused at an edge outside its region before anything is done, so
// the request has had no effect and is safe to send again. The URL comes from a response
// header, so we follow it only when it is a region of the host that was asked: the app's
// token goes with the request, and a URL anywhere else would be handed it. One resend per
// request is the bound, so a router that names another router in a circle ends after one hop.
type regionFollower struct {
	next  acceleration.HttpRequestDoer
	route *regionRoute
	// home is the router URL the generated client builds its requests for.
	home string
}

// Do sends the request and, on a wrong_region answer, sends it once more to the region named.
func (f regionFollower) Do(request *http.Request) (*http.Response, error) {
	if kept := f.route.current(f.home); kept != f.home {
		request = movedTo(request, kept)
	}
	response, err := f.next.Do(request)
	if err != nil {
		return nil, err
	}
	target, ok := wrongRegion(request, response)
	if !ok {
		return response, nil
	}
	retry, ok := replayedAt(request, target)
	if !ok {
		return response, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxRefusal))
	_ = response.Body.Close()

	again, err := f.next.Do(retry)
	if err != nil {
		return nil, err
	}
	// A second wrong_region is returned as it is and the host is not kept, since following it
	// could go on for ever.
	if _, refused := wrongRegion(retry, again); !refused {
		f.route.keep(target)
	}
	return again, nil
}

// wrongRegion returns the URL a 403 wrong_region sends request to. It returns false for any
// other answer, and for one that names a URL that is not a region of the host asked.
//
// It reads the start of the body to find the code and puts it back, so the answer is still
// whole for whoever gets it.
func wrongRegion(request *http.Request, response *http.Response) (string, bool) {
	if response.StatusCode != http.StatusForbidden {
		return "", false
	}
	target, ok := regionOf(request.URL, response.Header.Get(RegionURLHeader))
	if !ok {
		return "", false
	}

	head, _ := io.ReadAll(io.LimitReader(response.Body, maxRefusal))
	response.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), response.Body), response.Body}
	var envelope acceleration.ErrorResponse
	_ = json.Unmarshal(head, &envelope)
	return target, envelope.Error.Code == WrongRegionCode
}

// regionOf returns named without a trailing slash when it is the URL of a region on the domain
// that asked was served from. A path, another domain, a port, user info or the host that
// asked itself is not one.
func regionOf(asked *url.URL, named string) (string, bool) {
	label, domain, ok := strings.Cut(asked.Host, ".")
	if !ok || (label != "accelerate" && !strings.HasPrefix(label, regionLabel)) {
		return "", false
	}
	named = strings.TrimSuffix(named, "/")
	name := strings.TrimSuffix(strings.TrimPrefix(named, httpsPrefix+regionLabel), "."+domain)
	want, err := regionURLOn(domain, name)
	if err != nil || named != want || httpsPrefix+asked.Host == want {
		return "", false
	}
	return want, true
}

// movedTo returns request for the router at base, an https URL, with the same path, query and
// body.
func movedTo(request *http.Request, base string) *http.Request {
	moved := request.Clone(request.Context())
	moved.URL.Scheme = "https"
	moved.URL.Host = strings.TrimPrefix(base, httpsPrefix)
	moved.Host = moved.URL.Host
	return moved
}

// replayedAt returns request again for the router at base. It returns false when the body
// cannot be read a second time.
func replayedAt(request *http.Request, base string) (*http.Request, bool) {
	replay := movedTo(request, base)
	if request.Body == nil || request.Body == http.NoBody {
		return replay, true
	}
	if request.GetBody == nil {
		return nil, false
	}
	body, err := request.GetBody()
	if err != nil {
		return nil, false
	}
	replay.Body = body
	return replay, true
}
