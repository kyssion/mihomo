package geodata

import (
	"sync"
	"sync/atomic"
)

// Usage is shared by one configuration and its lazily loaded rule providers.
// Only the active configuration determines which databases get auto-updated.
type Usage struct {
	geoIP, geoSite, asn atomic.Bool
}

// Options belongs to a specific configuration. Parsers can load the data
// they need without publishing the candidate settings to running traffic.
type Options struct {
	Usage                                 *Usage
	Mode                                  bool
	Loader, Matcher                       string
	GeoIPURL, GeoSiteURL, MMDBURL, ASNURL string
	UserAgent                             string
}

func (o Options) Normalized() Options {
	if o.Usage == nil {
		o.Usage = new(Usage)
	}
	if o.Loader == "memc" {
		o.Loader = "memconservative"
	}
	switch o.Matcher {
	case "mph", "hybrid":
		o.Matcher = "mph"
	default:
		o.Matcher = "succinct"
	}
	return o
}

var (
	optionsMu sync.RWMutex
	current   = Options{Usage: new(Usage), Loader: "memconservative", Matcher: "succinct"}
)

func CurrentOptions() Options {
	optionsMu.RLock()
	defer optionsMu.RUnlock()
	return current
}

func SetOptions(options Options) {
	optionsMu.Lock()
	current = options.Normalized()
	optionsMu.Unlock()
}

func GeodataMode() bool { return CurrentOptions().Mode }

func SetGeodataMode(v bool) {
	optionsMu.Lock()
	current.Mode = v
	optionsMu.Unlock()
}

func LoaderName() string { return CurrentOptions().Loader }

func SetLoader(v string) {
	optionsMu.Lock()
	current.Loader = v
	current = current.Normalized()
	optionsMu.Unlock()
}

func SiteMatcherName() string { return CurrentOptions().Matcher }

func SetSiteMatcher(v string) {
	optionsMu.Lock()
	current.Matcher = v
	current = current.Normalized()
	optionsMu.Unlock()
}

func GeoIpUrl() string { return CurrentOptions().GeoIPURL }

func SetGeoIpUrl(v string) {
	optionsMu.Lock()
	current.GeoIPURL = v
	optionsMu.Unlock()
}

func GeoSiteUrl() string { return CurrentOptions().GeoSiteURL }

func SetGeoSiteUrl(v string) {
	optionsMu.Lock()
	current.GeoSiteURL = v
	optionsMu.Unlock()
}

func MmdbUrl() string { return CurrentOptions().MMDBURL }

func SetMmdbUrl(v string) {
	optionsMu.Lock()
	current.MMDBURL = v
	optionsMu.Unlock()
}

func ASNUrl() string { return CurrentOptions().ASNURL }

func SetASNUrl(v string) {
	optionsMu.Lock()
	current.ASNURL = v
	optionsMu.Unlock()
}
